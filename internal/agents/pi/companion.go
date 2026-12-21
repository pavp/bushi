package pi

import "github.com/pavp/bushi/internal/manifest"

const webAccessPackage = "npm:pi-web-access"

// Companions is pi-web-access, since Pi has no web search or fetch of its own.
func (a Adapter) Companions() []manifest.Companion {
	_, present := a.installedPackage(webAccessPackage)
	return []manifest.Companion{{
		ID:       "pi-web-access",
		Provides: "web search and fetch",
		Install:  a.inDir("pi", "install", webAccessPackage),
		Update:   a.inDir("pi", "update", "--extension", webAccessPackage),
		Remove:   a.inDir("pi", "remove", webAccessPackage),
		Present:  present,
	}}
}
