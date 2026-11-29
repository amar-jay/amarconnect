module amarconnect/examples/b

go 1.26.0

require (
	amarconnect v0.0.0
	github.com/google/flatbuffers v23.5.26+incompatible
	github.com/urfave/cli/v3 v3.14.0
)

require github.com/pelletier/go-toml/v2 v2.4.3 // indirect

replace amarconnect => ../..
