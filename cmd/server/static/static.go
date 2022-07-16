// Package static contains stuff for sending static (or semi-static/templated)
// http responses.
package static

import (
	_ "embed"
)

// I don't really need to template the index since it is completely static, but
// it's simpler to just use jade for all html.
//go:generate jade -pkg=static -writer index.pug

// Style embeds the content of the water.v2.1.1.min.css file.
// When this changes, make sure to change the url path as well, for cache busting
//go:embed water.v2.1.1.min.css
var Style string
