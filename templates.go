package main

import (
	"embed"
	"html/template"
	"net/http"
)

//go:embed templates
var templatesFS embed.FS

const appCSS = `
* { box-sizing: border-box; }
body { font-family: system-ui, -apple-system, "Segoe UI", sans-serif; margin: 0; background: #f6f7f9; color: #1c2333; line-height: 1.5; }
main { max-width: 760px; margin: 2rem auto; padding: 0 1rem 3rem; }
h1 { font-size: 1.6rem; margin: 0 0 .25rem; }
h2 { font-size: 1.15rem; margin: 2rem 0 .5rem; border-bottom: 1px solid #dfe3ea; padding-bottom: .25rem; }
p.muted, small.muted { color: #5b6472; }
.card { background: #fff; border: 1px solid #dfe3ea; border-radius: 10px; padding: 1rem 1.25rem; margin: 1rem 0; }
.status { font-weight: 700; padding: .35rem .7rem; border-radius: 999px; display: inline-block; }
.status-ok { background: #dcf5e3; color: #14532d; }
.status-warn { background: #fef3c7; color: #92400e; }
.status-bad { background: #fee2e2; color: #991b1b; }
label { display: block; font-weight: 600; margin: .6rem 0 .2rem; }
input[type=text], input[type=email], input[type=password], input[type=number], textarea {
  width: 100%; padding: .55rem .65rem; border: 1px solid #c6ccd6; border-radius: 6px; font: inherit; background: #fff;
}
textarea { min-height: 110px; font-family: ui-monospace, monospace; font-size: .9rem; }
button, .btn { background: #1f6feb; color: #fff; border: 0; border-radius: 6px; padding: .55rem 1rem; font: inherit; font-weight: 600; cursor: pointer; text-decoration: none; display: inline-block; }
button:hover, .btn:hover { background: #1a5fd0; }
button.danger { background: #dc2626; }
button.danger:hover { background: #b91c1c; }
button.secondary { background: #e5e9f0; color: #1c2333; }
button.secondary:hover { background: #d6dce6; }
button.big { font-size: 1.15rem; padding: .8rem 1.6rem; }
.row { display: flex; gap: .5rem; align-items: center; flex-wrap: wrap; }
table { width: 100%; border-collapse: collapse; }
td, th { padding: .45rem .3rem; border-bottom: 1px solid #eef1f5; text-align: left; vertical-align: top; }
code, .mono { font-family: ui-monospace, monospace; font-size: .88rem; word-break: break-all; }
.error { background: #fee2e2; color: #991b1b; border-radius: 6px; padding: .6rem .8rem; margin: .8rem 0; }
.notice { background: #dcf5e3; color: #14532d; border-radius: 6px; padding: .6rem .8rem; margin: .8rem 0; }
footer { margin-top: 3rem; color: #5b6472; font-size: .85rem; }
`

func render(w http.ResponseWriter, name string, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	data["CSS"] = template.CSS(appCSS)
	tmpl, err := template.ParseFS(templatesFS, "templates/"+name)
	if err != nil {
		http.Error(w, "template error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.Execute(w, data); err != nil {
		http.Error(w, "render error: "+err.Error(), http.StatusInternalServerError)
	}
}
