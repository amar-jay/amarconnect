package main

import (
	"amarconnect/example/gen/motion"
	"fmt"
	flatbuffers "github.com/google/flatbuffers/go"
	"time"
)

const motionTopic = "motion.acceleration"
const motionType = "ACCL"

type Reading struct {
	At           time.Time  `json:"at"`
	Acceleration [3]float64 `json:"acceleration_m_s2"`
}

func (r Reading) Encode() []byte {
	b := flatbuffers.NewBuilder(64)
	motion.AccelerationStart(b)
	motion.AccelerationAddAtUnixNanos(b, r.At.UnixNano())
	motion.AccelerationAddXMetersPerSecondSquared(b, r.Acceleration[0])
	motion.AccelerationAddYMetersPerSecondSquared(b, r.Acceleration[1])
	motion.AccelerationAddZMetersPerSecondSquared(b, r.Acceleration[2])
	b.FinishWithFileIdentifier(motion.AccelerationEnd(b), []byte(motionType))
	return b.FinishedBytes()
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
