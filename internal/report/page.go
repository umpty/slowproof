package report

import "html/template"

func page() *template.Template {
	return template.Must(template.New("report").Parse(pageSource))
}

// styleSource is put in the page as it is: the template would strip the comments of the stamp from it.
const styleSource = `/* Hallmark v2.0.0 · custom · shape: app screen · surface: absolute · posture: restrained · hero: none · nav: none · footer: none */
/* Hallmark · pre-emit critique: P4 H3 E4 S4 R4 V3 · weakest: H, a report has no hero by design, so the notice and the headline carry the first screen */
/* Hallmark · dismissed 58 · the words are the content of a report that a provider will read, they are not copy around a product */
:root {
  --paper: #fbfaf7;
  --ink: #1b1c1f;
  --muted: #5d6068;
  --line: #d9d6cd;
  --note: #efece3;
  --counted: #1f5fbf;
  --aside: #b4531a;
  --face: system-ui, -apple-system, "Segoe UI", Roboto, sans-serif;
  --measure: 46rem;
  --gap: 1.5rem;
}
@media (prefers-color-scheme: dark) {
  :root {
    --paper: #15161a;
    --ink: #ecebe6;
    --muted: #a3a6ae;
    --line: #34363d;
    --note: #1f2127;
    --counted: #6fa3f5;
    --aside: #f0a066;
  }
}
@media print {
  :root {
    --paper: #fffefb;
    --ink: #111111;
    --muted: #444444;
    --line: #bbbbbb;
    --note: #f2f2f2;
    --counted: #1f5fbf;
    --aside: #a14510;
  }
  table, svg, .scroll { break-inside: avoid; }
}
html, body { overflow-x: clip; }
* { box-sizing: border-box; }
body {
  margin: 0;
  background: var(--paper);
  color: var(--ink);
  font: 1rem/1.55 var(--face);
}
main {
  max-width: var(--measure);
  margin: 0 auto;
  padding: 2.5rem 1.25rem 4rem;
}
h1 { font-size: 2rem; line-height: 1.15; margin: 0 0 0.5rem; overflow-wrap: break-word; text-wrap: balance; }
h2 { font-size: 1.25rem; margin: 2.5rem 0 0.75rem; text-wrap: balance; }
h3 { font-size: 1.05rem; margin: 1.75rem 0 0.5rem; text-wrap: balance; }
p, li { max-width: 56ch; text-wrap: pretty; }
p { margin: 0 0 0.75rem; }
.period { color: var(--muted); margin-bottom: var(--gap); }
.notice {
  background: var(--note);
  border-left: 0.3rem solid var(--aside);
  padding: 0.75rem 1rem;
  margin-bottom: var(--gap);
}
.headline { font-size: 1.15rem; }
.scroll { overflow-x: auto; margin: 0 0 1rem; }
table { border-collapse: collapse; width: 100%; font-variant-numeric: tabular-nums; }
th, td { text-align: left; padding: 0.4rem 0.75rem 0.4rem 0; border-bottom: 1px solid var(--line); vertical-align: top; }
th { font-weight: 600; color: var(--muted); }
td.num, th.num { text-align: right; padding-right: 0; padding-left: 0.75rem; white-space: nowrap; }
ul { padding-left: 1.25rem; margin: 0 0 1rem; }
li { margin-bottom: 0.35rem; }
.chart { width: 100%; height: auto; display: block; margin: 0.5rem 0 1rem; }
.chart .axis { stroke: var(--ink); stroke-width: 1; }
.chart .level { stroke: var(--line); stroke-width: 1; stroke-dasharray: 4 3; }
.chart .tick { fill: var(--muted); font: 18px var(--face); }
.chart .title { fill: var(--ink); font: 600 19px var(--face); }
.chart .end { text-anchor: end; }
.chart .name { stroke: var(--paper); stroke-width: 6; stroke-linejoin: round; paint-order: stroke; }
.chart .dot { fill: var(--counted); }
.chart .aside { fill: none; stroke: var(--aside); stroke-width: 1.5; }
.chart .bar { fill: var(--counted); }
.foot { color: var(--muted); font-size: 0.9rem; margin-top: 3rem; }
@media (max-width: 30rem) {
  td.num, th.num { white-space: normal; }
  h1 { font-size: 1.6rem; }
  th, td { padding-right: 0.5rem; }
}
`

const pageSource = `<!doctype html>
<html lang="{{.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<meta name="description" content="{{.Words.Notice}}">
<title>{{.Words.Title}}</title>
<style>{{.Style}}</style>
</head>
<body>
<main>
<h1>{{.Words.Title}}</h1>
<p class="period">{{.Period}}</p>
<div class="notice">
{{range .Intro}}<p>{{.}}</p>
{{end}}</div>
{{range .Headline}}<p class="headline">{{.}}</p>
{{end}}
{{range .Directions}}
<section>
<h2>{{.Name}}</h2>
{{if .NoneYet}}<p>{{.NoneYet}}</p>{{end}}
{{range .Lines}}<p>{{.}}</p>
{{end}}
<div class="scroll"><table>
<thead><tr><th>{{$.Words.Level}}</th><th class="num">{{$.Words.Promised}}</th><th class="num">{{$.Words.Reached}}</th></tr></thead>
<tbody>
{{range .Table}}<tr><th>{{.Name}}</th>{{range .Cells}}<td class="num">{{.}}</td>{{end}}</tr>
{{end}}</tbody>
</table></div>
{{if .Chart}}{{.Chart}}{{end}}
{{if .Hours}}{{.Hours}}{{end}}
{{if .Aside}}<p>{{.Aside}}</p>{{end}}
</section>
{{end}}
<section>
<h2>{{.Words.GroupsTitle}}</h2>
<p>{{.Words.GroupsNote}}</p>
<div class="scroll"><table><tbody>
{{range .Groups}}<tr><th>{{.Name}}</th>{{range .Cells}}<td class="num">{{.}}</td>{{end}}</tr>
{{end}}</tbody></table></div>
{{if .Reasons}}<h3>{{.Words.ReasonsTitle}}</h3>
<div class="scroll"><table><tbody>
{{range .Reasons}}<tr><td>{{.Name}}</td>{{range .Cells}}<td class="num">{{.}}</td>{{end}}</tr>
{{end}}</tbody></table></div>
<p>{{.Words.UncertainText}}</p>{{end}}
{{if .Traffic}}<h3>{{.Words.TrafficTitle}}</h3>
<div class="scroll"><table><tbody>
{{range .Traffic}}<tr><td>{{.Name}}</td>{{range .Cells}}<td class="num">{{.}}</td>{{end}}</tr>
{{end}}</tbody></table></div>
<p>{{.Words.TrafficText}}</p>{{end}}
{{if .Causes}}<h3>{{.Words.CausesTitle}}</h3>
<div class="scroll"><table><tbody>
{{range .Causes}}<tr><td>{{.Name}}</td>{{range .Cells}}<td class="num">{{.}}</td>{{end}}</tr>
{{end}}</tbody></table></div>
{{if .Failed}}<p>{{.Failed}}</p>{{end}}{{end}}
</section>
<section>
<h2>{{.Words.Certain}}</h2>
<p>{{.Words.CertainText}}</p>
</section>
<section>
<h2>{{.Words.Rules}}</h2>
<ul>
{{range .Rules}}<li>{{.}}</li>
{{end}}</ul>
</section>
<section>
<h2>{{.Words.Method}}</h2>
<ul>
{{range .Method}}<li>{{.}}</li>
{{end}}</ul>
</section>
<section>
<h2>{{.Words.Contents}}</h2>
<ul>
{{range .Contents}}<li>{{.}}</li>
{{end}}</ul>
</section>
<p class="foot">{{.Footer}}</p>
</main>
</body>
</html>
`
