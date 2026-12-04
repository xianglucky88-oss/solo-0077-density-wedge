package web

import "embed"

//go:embed index.html grading.html css/*.css js/*.js
var Assets embed.FS
