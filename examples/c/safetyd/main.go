// Command safetyd evaluates robot health from peer telemetry and publishes a
// recoverable safety state on C's local broker.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/amar-jay/amarconnect"
	"github.com/amar-jay/amarconnect/examples/c/gen/safety"
	"github.com/urfave/cli/v3"
)

const (
	evaluationPeriod = time.Second
	inputMaxAge      = 2 * time.Second
	maxTiltRadians   = 0.6
)

type stateStore struct {
	mu    sync.RWMutex
	value *safety.StatusT
}

func main() {
	os.Exit(amarconnect.RunCommand(&cli.Command{
		Name:  "safetyd",
		Usage: "Evaluate and publish robot safety state",
		Commands: []*cli.Command{
			{Name: "run", Usage: "Continuously evaluate remote telemetry", Action: run},
			{Name: "evaluate", Usage: "Evaluate current peer telemetry once", Action: evaluateOnce},
			{Name: "latest", Usage: "Read the cached local safety state", Action: latest},
		},
	}, os.Args))
}

func run(ctx context.Context, _ *cli.Command) error {
	store := &stateStore{value: &safety.StatusT{
		EvaluatedAtUnixNanos: time.Now().UnixNano(),
		Level:                safety.LevelUnknown,
		Reason:               "waiting for telemetry",
	}}
	handler, err := amarconnect.ServiceHandler("safety", SafetyStatusOperation(store.snapshot))
	if err != nil {
		return err
	}
	return amarconnect.ServeUnixConfigured(ctx, "safety", amarconnect.UnixServeOptions{},
		func(ctx context.Context, sockets amarconnect.ProjectSockets) amarconnect.RequestHandler {
			changes := make(chan struct{}, 1)
			go func() {
				err := MaintainSafetyStatusState(ctx, sockets.Socket, evaluationPeriod, changes, store.snapshot)
				if err != nil && ctx.Err() == nil {
					slog.Error("safety state publisher stopped", "error", err)
				}
			}()
			go evaluateLoop(ctx, sockets.Socket, store, changes)
			return handler
		})
}

func evaluateLoop(ctx context.Context, socket string, store *stateStore, changes chan<- struct{}) {
	ticker := time.NewTicker(evaluationPeriod)
	defer ticker.Stop()
	var previousLevel safety.Level
	var previousReason string
	for {
		pollCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		current := evaluate(pollCtx, socket)
		cancel()
		store.replace(current)
		select {
		case changes <- struct{}{}:
		default:
		}
		if current.Level != previousLevel || current.Reason != previousReason {
			logStatus(current)
			previousLevel, previousReason = current.Level, current.Reason
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func evaluateOnce(ctx context.Context, cmd *cli.Command) error {
	sockets, err := amarconnect.LoadProjectSockets("project.toml")
	if err != nil {
		return err
	}
	pollCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return json.NewEncoder(cmd.Writer).Encode(toJSON(evaluate(pollCtx, sockets.Socket)))
}

func latest(ctx context.Context, cmd *cli.Command) error {
	sockets, err := amarconnect.LoadProjectSockets("project.toml")
	if err != nil {
		return err
	}
	current, err := LatestSafetyStatusState(ctx, sockets.Socket)
	if err != nil {
		return err
	}
	return json.NewEncoder(cmd.Writer).Encode(toJSON(current))
}

func evaluate(ctx context.Context, socket string) *safety.StatusT {
	current := &safety.StatusT{
		Level:       safety.LevelReady,
		WifiEnabled: true,
	}
	var reasons []string

	wifi, err := WifiStatus(ctx, socket)
	if err != nil {
		current.WifiEnabled = false
		reasons = append(reasons, "Wi-Fi state unavailable")
	} else {
		current.WifiAvailable = true
		current.WifiEnabled = wifi.Enabled
		if !wifi.Enabled {
			reasons = append(reasons, "Wi-Fi disabled")
		}
	}

	accel, err := LatestMotion(ctx, socket)
	if err != nil {
		reasons = append(reasons, "acceleration unavailable")
	} else {
		current.AccelerationAtUnixNanos = accel.AtUnixNanos
		current.AccelerationZ = accel.ZMetersPerSecondSquared
		current.AccelerationFresh = fresh(accel.AtUnixNanos, time.Now())
		if !current.AccelerationFresh {
			reasons = append(reasons, "acceleration stale")
		}
	}

	orientation, err := LatestOrientation(ctx, socket)
	if err != nil {
		reasons = append(reasons, "IMU orientation unavailable")
	} else {
		current.OrientationAtUnixNanos = orientation.AtUnixNanos
		current.RollRadians = orientation.RollRadians
		current.PitchRadians = orientation.PitchRadians
		current.YawRadians = orientation.YawRadians
		checkedAt := time.Now()
		current.OrientationFresh = fresh(orientation.AtUnixNanos, checkedAt) &&
			fresh(orientation.GyroAtUnixNanos, checkedAt) &&
			fresh(orientation.AccelerationAtUnixNanos, checkedAt)
		if !current.OrientationFresh {
			reasons = append(reasons, "IMU input stale")
		}
		if current.OrientationFresh &&
			(math.Abs(orientation.RollRadians) > maxTiltRadians ||
				math.Abs(orientation.PitchRadians) > maxTiltRadians) {
			current.Level = safety.LevelAlert
			reasons = append(reasons, "tilt threshold exceeded")
		}
	}

	if current.Level != safety.LevelAlert && len(reasons) > 0 {
		current.Level = safety.LevelDegraded
	}
	if len(reasons) == 0 {
		current.Reason = "all required inputs are fresh"
	} else {
		current.Reason = strings.Join(reasons, "; ")
	}
	current.EvaluatedAtUnixNanos = time.Now().UnixNano()
	return current
}

func fresh(atUnixNanos int64, now time.Time) bool {
	if atUnixNanos <= 0 {
		return false
	}
	age := now.Sub(time.Unix(0, atUnixNanos))
	return age >= 0 && age <= inputMaxAge
}

func (s *stateStore) snapshot(context.Context) (*safety.StatusT, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.value == nil {
		return nil, errors.New("safety state is not initialized")
	}
	copy := *s.value
	return &copy, nil
}

func (s *stateStore) replace(value *safety.StatusT) {
	s.mu.Lock()
	s.value = value
	s.mu.Unlock()
}

func logStatus(value *safety.StatusT) {
	slog.Info("robot safety state changed",
		"level", value.Level.String(),
		"reason", value.Reason,
		"wifi_enabled", value.WifiEnabled,
		"acceleration_fresh", value.AccelerationFresh,
		"orientation_fresh", value.OrientationFresh)
}

func toJSON(value *safety.StatusT) any {
	return struct {
		EvaluatedAt time.Time `json:"evaluated_at"`
		Level       string    `json:"level"`
		Reason      string    `json:"reason"`
		WifiKnown   bool      `json:"wifi_available"`
		WifiEnabled bool      `json:"wifi_enabled"`
		AccelFresh  bool      `json:"acceleration_fresh"`
		AccelAt     int64     `json:"acceleration_at_unix_nanos"`
		AccelZ      float64   `json:"acceleration_z"`
		IMUFresh    bool      `json:"orientation_fresh"`
		IMUAt       int64     `json:"orientation_at_unix_nanos"`
		Roll        float64   `json:"roll_radians"`
		Pitch       float64   `json:"pitch_radians"`
		Yaw         float64   `json:"yaw_radians"`
	}{
		EvaluatedAt: time.Unix(0, value.EvaluatedAtUnixNanos).UTC(),
		Level:       value.Level.String(),
		Reason:      value.Reason,
		WifiKnown:   value.WifiAvailable,
		WifiEnabled: value.WifiEnabled,
		AccelFresh:  value.AccelerationFresh,
		AccelAt:     value.AccelerationAtUnixNanos,
		AccelZ:      value.AccelerationZ,
		IMUFresh:    value.OrientationFresh,
		IMUAt:       value.OrientationAtUnixNanos,
		Roll:        value.RollRadians,
		Pitch:       value.PitchRadians,
		Yaw:         value.YawRadians,
	}
}
