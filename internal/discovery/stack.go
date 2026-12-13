package discovery

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"bluntcode/internal/core"
)

var frameworks = map[string]string{
	"react": "React", "react-dom": "React", "next": "Next.js", "vue": "Vue", "nuxt": "Nuxt",
	"@angular/core": "Angular", "svelte": "Svelte", "@sveltejs/kit": "SvelteKit",
	"astro": "Astro", "solid-js": "Solid", "react-native": "React Native", "expo": "Expo",
	"vite": "Vite", "express": "Express", "fastify": "Fastify", "@nestjs/core": "NestJS",
	"hono": "Hono", "electron": "Electron", "@tauri-apps/api": "Tauri",
	"@tanstack/react-start": "TanStack Start", "@tanstack/solid-start": "TanStack Start",
	"@tanstack/react-router": "TanStack Router", "@tanstack/solid-router": "TanStack Router",
	"@tanstack/react-query": "TanStack Query", "@tanstack/vue-query": "TanStack Query",
	"@tanstack/react-table": "TanStack Table",
}

// Frameworks reports evidence from selected files only. Never run project code
// or copy manifest values (which may contain credentials) into a scan.
func Frameworks(ctx context.Context, dir string, files []core.FileEntry) []string {
	seen := map[string]bool{}
	var root *os.Root
	defer func() {
		if root != nil {
			root.Close()
		}
	}()
	remaining := 64
	for _, file := range files {
		if ctx.Err() != nil {
			break
		}
		if !file.Selected {
			continue
		}
		switch filepath.Base(file.RelativePath) {
		case "angular.json":
			seen["Angular"] = true
		case "next.config.js", "next.config.mjs", "next.config.ts":
			seen["Next.js"] = true
		case "nuxt.config.ts", "nuxt.config.js":
			seen["Nuxt"] = true
		case "astro.config.mjs", "astro.config.ts":
			seen["Astro"] = true
		case "package.json":
			if remaining == 0 {
				continue
			}
			remaining--
			if root == nil {
				var err error
				root, err = os.OpenRoot(dir)
				if err != nil {
					continue
				}
			}
			for _, name := range packageFrameworks(root, file.RelativePath) {
				seen[name] = true
			}
		}
	}
	var out []string
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func packageFrameworks(root *os.Root, path string) []string {
	file, err := root.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	const limit = 512 << 10
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	var pkg struct{ Dependencies, DevDependencies, PeerDependencies map[string]string }
	if err != nil || len(data) > limit || json.Unmarshal(data, &pkg) != nil {
		return nil
	}
	var names []string
	for _, group := range []map[string]string{pkg.Dependencies, pkg.DevDependencies, pkg.PeerDependencies} {
		for dep := range group {
			if name, ok := frameworks[dep]; ok {
				names = append(names, name)
			} else if strings.HasPrefix(dep, "@tanstack/") {
				names = append(names, "TanStack")
			}
		}
	}
	return names
}
