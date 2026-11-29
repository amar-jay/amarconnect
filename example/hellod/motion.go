package main

import (
	"amarconnect/example/gen/motion"
	"fmt"
	"time"
)

const motionTopic = "motion.acceleration"

type Reading struct {
	At           time.Time  `json:"at"`
	Acceleration [3]float64 `json:"acceleration_m_s2"`
}

func decodeMotion(payload []byte) (value Reading, err error) {
	if len(payload) < 8 || !motion.AccelerationBufferHasIdentifier(payload) {
		return Reading{}, fmt.Errorf("expected an ACCL motion payload")
	}
	defer func() {
		if recover() != nil {
			value, err = Reading{}, fmt.Errorf("malformed motion payload")
		}
	}()
	sample := motion.GetRootAsAcceleration(payload, 0)
	return Reading{
		At:           time.Unix(0, sample.AtUnixNanos()).UTC(),
		Acceleration: [3]float64{sample.XMetersPerSecondSquared(), sample.YMetersPerSecondSquared(), sample.ZMetersPerSecondSquared()},
	}, nil
}
