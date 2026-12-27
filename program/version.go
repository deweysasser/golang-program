package program

import "runtime/debug"

// Version is set by the Makefile with a linker flag (-X .../program.Version=...).
var Version = "unknown"

// version returns Version, falling back to the module version recorded by
// `go install module@version` when the binary was not built by the Makefile.
func version() string {
	if Version != "unknown" {
		return Version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return Version
}
