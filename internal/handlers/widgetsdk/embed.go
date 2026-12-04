package widgetsdk

import _ "embed"

// Script is the canonical standalone Vera Embed Widget SDK served at /vera-widget.js.
//
//go:embed vera-widget.js
var Script []byte
