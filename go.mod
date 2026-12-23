module github.com/fmind/supagents/v3

go 1.27

ignore (
	claims
	examples
	skills
)

require (
	github.com/fmind/go-claims v0.2.3
	github.com/google/go-cmp v0.7.0
	github.com/pelletier/go-toml/v2 v2.4.3
	github.com/urfave/cli/v3 v3.16.2
	go.yaml.in/yaml/v4 v4.0.0
)

tool github.com/fmind/go-claims/cmd/go-claims
