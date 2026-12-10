package main

import "runtime/debug"

// buildVersion is the version Go stamped into this binary: the release tag when
// installed or built at one, else a version naming the commit, with "+dirty" for
// uncommitted changes. Nothing here has to be bumped by hand.
func buildVersion(info *debug.BuildInfo, ok bool) string {
	if !ok || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return "devel"
	}
	return info.Main.Version
}
