package version

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var versionFile string

var Current = strings.TrimSpace(versionFile)
