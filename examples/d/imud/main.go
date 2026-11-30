// Command imud fuses B's acceleration samples with D's gyro stream.
package main

import (
	"context"
	"log/slog"
	"math"
	"os"
	"time"

	"github.com/amar-jay/amarconnect"
	"github.com/amar-jay/amarconnect/examples/d/gen/imu"
	"github.com/amar-jay/amarconnect/examples/d/gen/motion"
	"github.com/urfave/cli/v3"
)

const (
	complementaryGyroWeight = 0.98
	defaultSamplePeriod     = 50 * time.Millisecond
)

func main() {
	os.Exit(amarconnect.RunCommand(&cli.Command{
		Name: "imud",
		Commands: []*cli.Command{
			{Name: "run", Usage: "Fuse gyro and acceleration into IMU orientation", Action: run},
		},
	}, os.Args))
}

func run(ctx context.Context, _ *cli.Command) error {
	sockets, err := amarconnect.LoadProjectSockets("project.toml")
	if err != nil {
		return err
	}
	return amarconnect.RetryUnavailable(ctx, func(progress func()) error {
		receive, closeStream, err := SubscribeGyro(ctx, sockets.Socket)
		if err != nil {
			return err
		}
		defer closeStream()

		var roll, pitch, yaw float64
		var previousAt int64
		initialized := false
		for {
			gyro, err := receive()
			if err != nil {
				return err
			}
			progress()
			accel, err := LatestMotion(ctx, sockets.Socket)
			if err != nil {
				switch amarconnect.CodeOf(err) {
				case amarconnect.ErrorCodeNotFound, amarconnect.ErrorCodeUnavailable,
					amarconnect.ErrorCodeDeadlineExceeded, amarconnect.ErrorCodeResourceExhausted:
					slog.Debug("waiting for acceleration sample", "error", err)
					continue
				default:
					return err
				}
			}
			if !fresh(accel.AtUnixNanos, time.Now()) {
				slog.Warn("acceleration sample is stale; withholding IMU output")
				continue
			}

			accelRoll, accelPitch := accelerationAngles(accel)
			if !initialized {
				roll, pitch = accelRoll, accelPitch
				initialized = true
			} else {
				dt := samplePeriod(gyro.AtUnixNanos, previousAt)
				roll = complementaryGyroWeight*(roll+gyro.XRadiansPerSecond*dt) +
					(1-complementaryGyroWeight)*accelRoll
				pitch = complementaryGyroWeight*(pitch+gyro.YRadiansPerSecond*dt) +
					(1-complementaryGyroWeight)*accelPitch
				yaw += gyro.ZRadiansPerSecond * dt
			}
			previousAt = gyro.AtUnixNanos

			sample := &imu.OrientationT{
				AtUnixNanos:             time.Now().UnixNano(),
				GyroAtUnixNanos:         gyro.AtUnixNanos,
				AccelerationAtUnixNanos: accel.AtUnixNanos,
				RollRadians:             roll,
				PitchRadians:            pitch,
				YawRadians:              yaw,
			}
			if err := PublishOrientation(ctx, sockets.Socket, sample); err != nil {
				return err
			}
		}
	})
}

func fresh(atUnixNanos int64, now time.Time) bool {
	if atUnixNanos <= 0 {
		return false
	}
	age := now.Sub(time.Unix(0, atUnixNanos))
	return age >= 0 && age <= 2*time.Second
}

func accelerationAngles(accel *motion.AccelerationT) (float64, float64) {
	roll := math.Atan2(accel.YMetersPerSecondSquared, accel.ZMetersPerSecondSquared)
	pitch := math.Atan2(-accel.XMetersPerSecondSquared,
		math.Hypot(accel.YMetersPerSecondSquared, accel.ZMetersPerSecondSquared))
	return roll, pitch
}

func samplePeriod(current, previous int64) float64 {
	if previous == 0 || current <= previous {
		return defaultSamplePeriod.Seconds()
	}
	dt := time.Duration(current - previous).Seconds()
	if dt > time.Second.Seconds() {
		return defaultSamplePeriod.Seconds()
	}
	return dt
}
