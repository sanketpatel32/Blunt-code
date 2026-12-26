package structure

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"text/scanner"
	"unicode"

	"bluntcode/internal/analyzers"
)

type manifest struct {
	Private                                                       bool
	Dependencies, OptionalDependencies, PeerDependencies, Scripts map[string]string
	used                                                          map[string]bool
	hasSource, dynamic, linked, aliases                           bool
	lines                                                         map[string]int
}

type reference struct {
	spec           string
	line           int
	names          []string
	typeOnly, lazy bool
}

type module struct {
	refs                      []reference
	exports                   map[string]int
	used                      map[string]bool
	edges                     []reference
	dynamic, imported, opaque bool
	limited                   bool
}

var packageKey = regexp.MustCompile(`"((?:@[a-zA-Z0-9_.-]+/)?[a-zA-Z0-9_.-]+)"[ \t]*:`)
var scriptWord = regexp.MustCompile(`[@a-zA-Z0-9_./-]+`)

// Resolve ordinary manifest keys in one pass. Never echo arbitrary JSON keys
// or include version strings in diagnostics.
func (m *manifest) locate(data []byte) {
	m.lines = map[string]int{}
	m.used = map[string]bool{}
	for _, cmd := range m.Scripts {
		for _, word := range scriptWord.FindAllString(cmd, -1) {
			m.used[packageName(word)] = true
		}
	}
	section := bytes.Index(data, []byte(`"dependencies"`))
	if section < 0 {
		return
	}
	line := 1 + bytes.Count(data[:section], []byte{'\n'})
	for raw := range bytes.Lines(data[section:]) {
		for _, match := range packageKey.FindAllSubmatch(raw, -1) {
			key := string(match[1])
			if _, ok := m.Dependencies[key]; ok && len(key) <= 214 && m.lines[key] == 0 {
				m.lines[key] = line
			}
		}
		line++
	}
}

// Scan module declarations without executing the project. Comments, quoted
// strings and template bodies are single tokens. Only literal paths can
// create graph edges. An opaque consumer disables unused-export suggestions.
func readModule(data []byte) *module {
	m := &module{exports: map[string]int{}, used: map[string]bool{}}
	var s scanner.Scanner
	s.Init(bytes.NewReader(data))
	s.Mode = scanner.ScanIdents | scanner.ScanChars | scanner.ScanStrings | scanner.ScanRawStrings | scanner.ScanComments | scanner.SkipComments
	// Single quotes enclose strings in JS, not single Go runes.
	s.Error = func(*scanner.Scanner, string) {}
	s.IsIdentRune = func(r rune, i int) bool {
		return r == '$' || r == '_' || unicode.IsLetter(r) || i > 0 && unicode.IsDigit(r)
	}
	var kind rune
	var pending string
	next := func() string {
		if pending != "" {
			t := pending
			pending = ""
			return t
		}
		kind = s.Scan()
		if kind == scanner.EOF {
			return ""
		}
		return s.TokenText()
	}
	for t := next(); t != ""; t = next() {
		if t != "import" && t != "export" && t != "require" {
			continue
		}
		r := reference{line: s.Position.Line}
		if len(m.refs)+len(m.exports) >= 10000 {
			m.limited = true
			break
		}
		part := next()
		if part == "." {
			if t == "import" && next() == "meta" && next() == "." && strings.HasPrefix(next(), "glob") {
				m.dynamic = true
			}
			continue
		}
		if part == "type" {
			r.typeOnly = true
			part = next()
			if t == "export" && part != "{" && part != "*" {
				continue
			}
		}
		if part == "(" {
			part = next()
			if !quoted(part) || next() != ")" {
				m.dynamic = true
				continue
			}
			r.lazy = t == "import"
		} else if t == "require" {
			continue
		} else if t == "export" && part != "*" && part != "{" {
			if part == "async" {
				part = next()
			}
			switch part {
			case "function", "const", "class", "let", "var":
				if name := next(); kind == scanner.Ident && len(name) <= 256 {
					m.exports[name] = r.line
				}
			}
			continue
		} else if !quoted(part) {
			// Only explicit named imports give a complete list of consumed
			// symbols. Default, namespace and barrel imports stay conservative.
			named := part == "{"
			wantName := false
			allTypes, typeName := named, false
			for n := 0; n < 512 && part != "" && part != ";" && part != "from"; n++ {
				if named {
					switch part {
					case "{", ",":
						wantName = true
						typeName = false
					case "}", "as":
						wantName = false
					case "type":
						typeName = wantName
					default:
						if wantName {
							allTypes = allTypes && typeName
							r.names = append(r.names, part)
							wantName = false
						}
					}
				}
				if part == "}" {
					part = next()
					break
				}
				part = next()
			}
			if part != "from" {
				if part == "import" || part == "export" || part == "require" {
					pending = part
				}
				continue
			}
			r.typeOnly = r.typeOnly || allTypes && len(r.names) > 0
			if t == "export" {
				r.names = nil
			} // Re-exports are opaque consumers.
			part = next()
		}
		if !quoted(part) {
			continue
		}
		r.spec = part[1 : len(part)-1]
		if strings.Contains(r.spec, "\\") || len(r.spec) > 1024 {
			m.dynamic = true
			continue
		}
		m.refs = append(m.refs, r)
	}
	return m
}

func quoted(t string) bool {
	return len(t) > 2 && (t[0] == '\'' || t[0] == '"') && t[0] == t[len(t)-1]
}

// Resolve exact spelling first. A second lookup may suggest a unique
// case-only match, without turning the broken import into a runtime edge.
func resolve(file, spec string, lookup func(string) string) string {
	if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
		return ""
	}
	base := path.Join(path.Dir(file), spec)
	if exact := lookup(base); exact != "" {
		return exact
	}
	switch path.Ext(base) {
	case ".js", ".jsx", ".mjs", ".cjs":
		base = strings.TrimSuffix(base, path.Ext(base))
	}
	for _, stem := range []string{base, base + "/index"} {
		for _, ext := range []string{".ts", ".tsx", ".js", ".jsx", ".mts", ".cts", ".mjs", ".cjs"} {
			if target := lookup(stem + ext); target != "" {
				return target
			}
		}
	}
	return ""
}

func (p *project) owner(file string) *manifest {
	for dir := path.Dir(file); ; dir = path.Dir(dir) {
		if m, ok := p.manifests[dir]; ok {
			return m
		}
		if dir == "." || dir == "/" {
			return nil
		}
	}
}

func packageName(spec string) string {
	name, rest, sub := strings.Cut(spec, "/")
	if sub && strings.HasPrefix(name, "@") {
		part, _, _ := strings.Cut(rest, "/")
		return name + "/" + part
	}
	return name
}

func (p *project) analyzeModules(ctx context.Context) error {
	files := slices.Sorted(maps.Keys(p.modules))
	folded := make(map[string]string, len(files))
	for _, file := range files {
		key := strings.ToLower(file)
		if _, exists := folded[key]; exists {
			folded[key] = ""
		} else {
			folded[key] = file
		}
	}
	exact := func(name string) string {
		if p.modules[name] != nil {
			return name
		}
		return ""
	}
	insensitive := func(name string) string { return folded[strings.ToLower(name)] }
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		m := p.modules[file]
		owner := p.owner(file)
		if owner != nil {
			if owner.used == nil {
				owner.used = map[string]bool{}
			}
			owner.hasSource = true
			// JSX transforms can insert a React runtime import at build time.
			if strings.HasSuffix(strings.ToLower(file), ".tsx") || strings.HasSuffix(strings.ToLower(file), ".jsx") {
				owner.used["react"] = true
			}
			owner.dynamic = owner.dynamic || m.dynamic
		}
		imports := map[string]bool{}
		for _, r := range m.refs {
			imports[r.spec] = true
			if owner != nil {
				owner.used[packageName(r.spec)] = true
			}
			target := resolve(file, r.spec, exact)
			if target == "" && !p.incomplete {
				if match := resolve(file, r.spec, insensitive); match != "" {
					p.report(location{file, r.line}, "import-case-mismatch", analyzers.SeverityMedium, analyzers.CategoryCorrectness,
						"Import differs from the file name by case", fmt.Sprintf("The relative import only matches %s when case is ignored.", match),
						"Match directory and file capitalization so the import works on case-sensitive systems.")
					// A misspelled reference is evidence of use, not a reason to remove the module.
					p.modules[match].imported = true
					p.modules[match].opaque = true
					continue
				}
			}
			if target == "" {
				if owner != nil && (strings.HasPrefix(r.spec, "@/") || strings.HasPrefix(r.spec, "~/") || strings.HasPrefix(r.spec, "#")) {
					owner.aliases = true
				}
				continue
			}
			if owner != nil {
				owner.linked = true
			}
			dest := p.modules[target]
			dest.imported = true
			if len(r.names) == 0 {
				dest.opaque = true
			}
			for _, name := range r.names {
				dest.used[name] = true
			}
			if !r.typeOnly && !r.lazy {
				m.edges = append(m.edges, reference{spec: target, line: r.line})
			}
		}
		p.fanout(file, len(imports))
	}
	if err := p.cycles(ctx, files); err != nil {
		return err
	}
	if p.incomplete {
		return nil
	}
	for _, file := range files {
		m := p.modules[file]
		owner := p.owner(file)
		if owner == nil || !owner.Private || owner.dynamic || owner.aliases || m.opaque || strings.HasPrefix(path.Base(file), "index.") {
			continue
		}
		if !m.imported {
			dir := path.Base(path.Dir(file))
			if owner.linked && len(m.exports) > 0 && (dir == "lib" || dir == "utils" || dir == "helpers") && !strings.Contains(file, ".test.") && !strings.Contains(file, ".spec.") {
				p.add(location{file, 1}, "unreferenced-module", analyzers.SeverityLow, "Possibly unused module", "No selected module imports this helper file by a relative path.", "Check aliases, framework discovery and package entry points before removing the file.")
			}
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(m.exports)) {
			if !m.used[name] {
				p.add(location{file, m.exports[name]}, "unused-export", analyzers.SeverityLow, "Possibly unused export", fmt.Sprintf("No selected relative import names %s.", name), "Check aliases, framework entry points and external consumers before making this symbol private.")
			}
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(p.manifests)) {
		m := p.manifests[dir]
		if m == nil || !m.Private || m.dynamic || !m.hasSource {
			continue
		}
		for _, dep := range slices.Sorted(maps.Keys(m.Dependencies)) {
			if m.lines[dep] == 0 || m.used[dep] || m.OptionalDependencies[dep] != "" || m.PeerDependencies[dep] != "" {
				continue
			}
			p.add(location{path.Join(dir, "package.json"), m.lines[dep]}, "unused-dependency", analyzers.SeverityLow, "Possibly unused runtime dependency", fmt.Sprintf("No selected JavaScript or TypeScript import references %s.", dep), "Check plugins, build configuration and runtime loading before removing this package.")
		}
	}
	return nil
}

// A back edge into the active DFS stack proves a cycle. Report its actual
// import chain and closing line without enumerating every possible path.
func (p *project) cycles(ctx context.Context, files []string) error {
	seen := map[string]bool{}
	active := map[string]int{}
	var stack []string
	var visit func(string)
	visit = func(file string) {
		if seen[file] || ctx.Err() != nil || p.truncated {
			return
		}
		seen[file] = true
		active[file] = len(stack)
		stack = append(stack, file)
		reported := false
		for _, e := range p.modules[file].edges {
			if start, ok := active[e.spec]; ok {
				if reported {
					continue
				}
				chain := stack[start:]
				if len(chain) > 12 {
					chain = append(slices.Clone(chain[:5]), append([]string{"..."}, chain[len(chain)-5:]...)...)
				}
				p.add(location{file, e.line}, "import-cycle", analyzers.SeverityMedium, "Circular module import", strings.Join(chain, " -> ")+" -> "+e.spec, "Move shared definitions to a module that neither side needs to import back from.")
				reported = true
			} else {
				visit(e.spec)
			}
		}
		stack = stack[:len(stack)-1]
		delete(active, file)
	}
	for _, file := range files {
		visit(file)
	}
	return ctx.Err()
}
