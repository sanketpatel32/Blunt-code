// Package skills ships the same files as the standalone skill archive.
package skills

import "embed"

//go:embed bluntcode/SKILL.md bluntcode/agents/openai.yaml
var Files embed.FS
