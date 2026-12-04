package web

import "embed"

//go:embed index.html realign.html css/*.css js/*.js
var Assets embed.FS
