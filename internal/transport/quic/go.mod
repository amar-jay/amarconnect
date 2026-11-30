module github.com/amar-jay/amarconnect/internal/transport/quic

go 1.26.0

require (
	github.com/amar-jay/amarconnect v0.0.0
	github.com/quic-go/quic-go v0.66.0
)

require (
	github.com/google/flatbuffers v23.5.26+incompatible // indirect
	golang.org/x/crypto v0.54.0 // indirect
	golang.org/x/net v0.56.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
)

replace github.com/amar-jay/amarconnect => ../../..
