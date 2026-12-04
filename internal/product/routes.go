package product

import (
	"local/density-wedge/internal/film"
	"local/density-wedge/internal/webkit"
	"net/http"
)

const endpoint = "/api/density-wedge"

func Routes() webkit.Routes {
	return webkit.Routes{
		Path:       endpoint,
		BodyLimit:  10 << 20,
		Sample:     func() any { return sample() },
		Acceptance: func() any { return acceptance() },
		Work:       work,
		Grading:    gradingWork,
		Checks:     checks(),
	}
}
func work(w http.ResponseWriter, r *http.Request) {
	var in film.Input
	if e := webkit.Decode(r, &in); e != nil {
		webkit.Problem(w, 400, e)
		return
	}
	out, e := film.Process(r.Context(), in)
	if e != nil {
		webkit.Problem(w, 422, e)
		return
	}
	webkit.JSON(w, 200, out)
}

// gradingWork 运行首次反求并产出调色件：默认返回自描述 JSON 包；
// ?format=html 返回可双击独立重开的单文件 HTML 调色件。
func gradingWork(w http.ResponseWriter, r *http.Request) {
	var in film.Input
	if e := webkit.Decode(r, &in); e != nil {
		webkit.Problem(w, 400, e)
		return
	}
	out, e := film.Process(r.Context(), in)
	if e != nil {
		webkit.Problem(w, 422, e)
		return
	}
	pkg, e := film.BuildGradingPackage(in, out)
	if e != nil {
		webkit.Problem(w, 500, e)
		return
	}
	if r.URL.Query().Get("format") == "html" {
		html, e := standaloneGradingHTML(pkg)
		if e != nil {
			webkit.Problem(w, 500, e)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Disposition", gradingContentDisposition())
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(html)
		return
	}
	webkit.JSON(w, http.StatusOK, pkg)
}
