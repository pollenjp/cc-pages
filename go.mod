module github.com/pollenjp/cc-pages

go 1.27.5

require github.com/BurntSushi/toml v1.6.0

tool (
	github.com/pollenjp/cc-pages/scripts/cmd/release-notes
	github.com/pollenjp/cc-pages/scripts/cmd/windows-dist
	github.com/pollenjp/cc-pages/scripts/cmd/windows-smoke
)
