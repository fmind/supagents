module github.com/fmind/supagents/v5

go 1.27

ignore (
	claims
	docs
	examples
	skills
)

require (
	github.com/fmind/go-claims v0.6.0
	github.com/google/go-cmp v0.7.0
	github.com/pelletier/go-toml/v2 v2.4.3
	github.com/urfave/cli/v3 v3.16.3
	go.yaml.in/yaml/v4 v4.0.0
	golang.org/x/term v0.49.0
)

require golang.org/x/sys v0.51.0 // indirect

tool github.com/fmind/go-claims/cmd/go-claims
