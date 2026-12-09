package bundled

import "embed"

//go:embed toolbox-*/plugin.json debug-cpp/plugin.json debug-cpp/README.md
var Plugins embed.FS
