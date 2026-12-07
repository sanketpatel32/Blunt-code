package prscan

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"bluntcode/internal/database"
	"bluntcode/internal/diffclassify"
	"bluntcode/internal/forge"
)

const (
	maxCommentRows  = 20
	maxCommentChars = 60000
	maxPathRunes    = 300
	maxRuleRunes    = 120
)

// CommentMarker is this installation's hidden marker. It ends every summary
// comment and is how a lost POST is found again.
func CommentMarker(installID string) string {
	return "<!-- bluntcode:summary v1 id=" + installID + " -->"
}

// commentInput holds everything a summary comment may contain. It has no
// field for finding messages, titles or snippets, so none can be rendered.
type commentInput struct {
	Repo       forge.RepoRef
	HeadSHA    string
	BaseTipSHA string
	Verdict    string
	Counts     diffclassify.DiffCounts
	Rows       []database.PRCommentFinding
	Version    string
	InstallID  string
}

var verdictText = map[string]string{
	"block":      "**Block**: Introduced findings met the blocking rule.",
	"warn":       "**Warn**: Introduced or Related findings remain.",
	"pass":       "**Pass**: no Introduced or Related findings.",
	"incomplete": "**Incomplete**: an applicable analyzer failed or an in-scope file was skipped, so this result is not a pass.",
}

// renderComment builds the body. Rows are dropped from the end until the
// body fits limit bytes; the marker always stays last.
func renderComment(in commentInput, limit int) string {
	rows := in.Rows
	if len(rows) > maxCommentRows {
		rows = rows[:maxCommentRows]
	}
	for shown := len(rows); ; shown-- {
		body := renderCommentRows(in, rows[:shown], len(rows)-shown)
		if len(body) <= limit || shown == 0 {
			return body
		}
	}
}

func renderCommentRows(in commentInput, rows []database.PRCommentFinding, dropped int) string {
	var b strings.Builder
	verdict, ok := verdictText[in.Verdict]
	if !ok {
		verdict = "**Unknown verdict**"
	}
	b.WriteString("### Blunt Code PR scan\n\n" + verdict + "\n\n")
	b.WriteString("| Introduced | Related | Existing | Not evaluated |\n| ---: | ---: | ---: | ---: |\n")
	fmt.Fprintf(&b, "| %d | %d | %d | %d |\n\n", in.Counts.Introduced, in.Counts.Related, in.Counts.Existing, in.Counts.NotEvaluated)
	if len(rows) > 0 {
		fmt.Fprintf(&b, "**Introduced findings** (showing %d of %d)\n\n", len(rows), in.Counts.Introduced)
		b.WriteString("| Severity | Rule | Analyzer | Location |\n| :--- | :--- | :--- | :--- |\n")
		for _, row := range rows {
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", severityLabel(row.Severity), mdText(row.RuleID, maxRuleRunes), mdText(row.AnalyzerID, maxRuleRunes), locationCell(in, row))
		}
		if dropped > 0 {
			fmt.Fprintf(&b, "\n%d more rows left out to fit the comment size limit.\n", dropped)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "Fixed: %d · head `%s` · base tip `%s` · Blunt Code %s\n\n", in.Counts.Fixed, shortSHA(in.HeadSHA), shortSHA(in.BaseTipSHA), mdText(in.Version, 40))
	b.WriteString(CommentMarker(in.InstallID) + "\n")
	return b.String()
}

func severityLabel(severity string) string {
	switch severity {
	case "critical", "high", "medium", "low", "info":
		return severity
	}
	return "unknown"
}

func shortSHA(sha string) string {
	if len(sha) < 12 || !isHexString(sha) {
		return "unknown"
	}
	return strings.ToLower(sha[:12])
}

func isHexString(value string) bool {
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return value != ""
}

// locationCell links path:line to the pinned head SHA. The link text is
// escaped like every other field and the URL is percent-encoded, so neither
// can close the link or the table cell.
func locationCell(in commentInput, row database.PRCommentFinding) string {
	if row.Path == "" {
		return "project"
	}
	text := mdText(row.Path, maxPathRunes)
	anchor := ""
	if row.Line > 0 {
		text += "&#58;" + strconv.Itoa(row.Line)
		if in.Repo.Host == forge.HostGitHub {
			anchor = "#L" + strconv.Itoa(row.Line)
		} else {
			anchor = "#lines-" + strconv.Itoa(row.Line)
		}
	}
	if len(in.HeadSHA) != 40 || !isHexString(in.HeadSHA) {
		return text
	}
	view := "/blob/"
	if in.Repo.Host == forge.HostBitbucket {
		view = "/src/"
	}
	link := "https://" + string(in.Repo.Host) + "/" + urlSegment(in.Repo.Owner) + "/" + urlSegment(in.Repo.Repo) + view + strings.ToLower(in.HeadSHA) + "/" + urlPath(row.Path) + anchor
	return "[" + text + "](" + link + ")"
}

func urlPath(path string) string {
	parts := strings.Split(path, "/")
	for i := range parts {
		parts[i] = urlSegment(parts[i])
	}
	return strings.Join(parts, "/")
}

// urlSegment keeps only RFC 3986 unreserved bytes; everything else, including
// ( ) [ ] and spaces that could end a Markdown link, is percent-encoded.
func urlSegment(value string) string {
	var b strings.Builder
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// mdText makes untrusted text inert in GitHub and Bitbucket Markdown. It
// strips control and format characters (bidi overrides, zero-width), caps the
// length, and writes every ASCII punctuation character as a numeric entity.
// Entities are literal text in CommonMark, never syntax, so `|`, backticks,
// `](`, `<!--` and emphasis cannot form structure, and the raw body can never
// contain a second marker. A word joiner after @ and # stops mentions and
// issue references from notifying anyone.
func mdText(value string, maxRunes int) string {
	var b strings.Builder
	count := 0
	for _, r := range strings.ToValidUTF8(value, "") {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.In(r, unicode.Zl, unicode.Zp) || r == utf8.RuneError {
			continue
		}
		if count == maxRunes {
			b.WriteString("…")
			break
		}
		count++
		if r < 0x80 && unicode.IsPunct(r) || r < 0x80 && unicode.IsSymbol(r) {
			fmt.Fprintf(&b, "&#%d;", r)
			if r == '@' || r == '#' {
				b.WriteRune('\u2060')
			}
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
