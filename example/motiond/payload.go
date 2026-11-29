package main

import (
	"amarconnect/example/gen/motion"
	"fmt"
	flatbuffers "github.com/google/flatbuffers/go"
)

const motionTopic = "motion.acceleration"
const motionType = motion.AccelerationIdentifier

func encodeMotion(r *motion.AccelerationT) []byte {
	b := flatbuffers.NewBuilder(64)
	motion.FinishAccelerationBuffer(b, r.Pack(b))
	return b.FinishedBytes()
}

func decodeMotion(payload []byte) (value *motion.AccelerationT, err error) {
	if len(payload) < 8 || !motion.AccelerationBufferHasIdentifier(payload) {
		return nil, fmt.Errorf("expected an ACCL motion payload")
	}
	defer func() {
		if recover() != nil {
			value, err = nil, fmt.Errorf("malformed motion payload")
		}
	}()
	return motion.GetRootAsAcceleration(payload, 0).UnPack(), nil
}
