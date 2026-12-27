package secrets

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/redact"
)

var endPrivateKeyRe = regexp.MustCompile(`-{4,5} ?END [A-Z0-9 ._-]*(?:PRIVATE|SECRET) KEY(?: BLOCK)? ?-{4,5}`)

var (
	puttyPrivateLinesRe = regexp.MustCompile(`^\s*Private-Lines: ([0-9]+)`)
	puttyPrivateMACRe   = regexp.MustCompile(`^\s*Private-(?:MAC|Hash): `)
)

// MaskPrivateKeyBlocks replaces every line of each private key block in text
// with ***, preserving line count so positions stay aligned with the source.
// The detector only matches the BEGIN marker, but everything through the END
// marker is key material; a block truncated before its END marker is redacted
// to the end of the text because there is no safe way to tell where the key
// body stops. PuTTY .ppk files have no BEGIN/END armor: the count line itself
// is harmless, but the counted base64 lines and the Private-MAC oracle are
// redacted.
func MaskPrivateKeyBlocks(text string) string {
	if !privateKeyRe.MatchString(text) && !strings.Contains(text, "Private-Lines: ") {
		return text
	}
	lines := strings.SplitAfter(text, "\n")
	inBlock := false
	puttyRemaining := 0
	for i, line := range lines {
		switch {
		case inBlock:
			lines[i] = redactLine(line)
			if endPrivateKeyRe.MatchString(line) {
				inBlock = false
			}
		case puttyRemaining > 0:
			lines[i] = redactLine(line)
			puttyRemaining--
		case privateKeyRe.MatchString(line):
			lines[i] = redactLine(line)
			if !endPrivateKeyRe.MatchString(line) {
				inBlock = true
			}
		case puttyPrivateMACRe.MatchString(line):
			// The MAC is a keyed check over the private material: for an
			// encrypted key it is exactly the oracle a passphrase cracker needs.
			lines[i] = redactLine(line)
		default:
			if loc := puttyPrivateLinesRe.FindStringSubmatch(line); loc != nil {
				if n, err := strconv.Atoi(loc[1]); err == nil {
					puttyRemaining = n
				} else {
					// A count too large to parse is malformed input; redact to
					// the end of the text rather than leaving key bytes behind.
					puttyRemaining = len(lines)
				}
			}
		}
	}
	return strings.Join(lines, "")
}

// redactLine keeps exactly the trailing newline so line alignment survives.
func redactLine(line string) string {
	if strings.HasSuffix(line, "\r\n") {
		return "***\r\n"
	}
	if strings.HasSuffix(line, "\n") {
		return "***\n"
	}
	if strings.HasSuffix(line, "\r") {
		return "***\r"
	}
	return "***"
}

// Mask replaces every secret the detector recognizes in text with ***.
// It is for diagnostics crossing a trust boundary; scan findings keep their
// narrower preview metadata instead. Longer matches are masked first so an
// overlapping structured value cannot leave a suffix behind.
func Mask(text string) string {
	if text == "" {
		return text
	}
	text = MaskPrivateKeyBlocks(text)
	return maskMatches(text, detect([]byte(text)))
}

func maskMatches(text string, matches []match) string {
	if len(matches) == 0 {
		return text
	}
	sort.SliceStable(matches, func(i, j int) bool { return len(matches[i].secret) > len(matches[j].secret) })
	out := text
	seen := map[string]bool{}
	for _, match := range matches {
		if match.secret == "" || seen[match.secret] {
			continue
		}
		seen[match.secret] = true
		out = strings.ReplaceAll(out, match.secret, "***")
	}
	return out
}

// MaxBufferBytes keeps previews within the same bounds as file scans.
const MaxBufferBytes = maxScanBytes

// BufferIssue intentionally omits source text, assignment names and value previews.
type BufferIssue struct {
	Line     int                `json:"line"`
	Column   int                `json:"column"`
	Rule     string             `json:"rule"`
	Title    string             `json:"title"`
	Severity analyzers.Severity `json:"severity"`
}

// CheckBuffer checks the whole editor buffer, even lines with inline ignores.
// Return only line numbers for copying, so selecting part of a value or the
// middle of an armored key cannot bypass the surrounding context.
func CheckBuffer(data []byte) ([]BufferIssue, []int, bool) {
	if len(data) > MaxBufferBytes {
		return nil, nil, false
	}
	matches := detect(data)
	if len(matches) > maxFindingsPerFile {
		return nil, nil, false
	}
	issues := make([]BufferIssue, 0, len(matches))
	for _, m := range matches {
		line, column := position(data, m.start)
		issues = append(issues, BufferIssue{line, column, m.rule, m.kind, severityFor(m.rule)})
	}
	original := string(data)
	masked := redact.Credentials(maskMatches(MaskPrivateKeyBlocks(original), matches))
	lines := []int{}
	for n := 1; original != ""; n++ {
		before, rest, more := strings.Cut(original, "\n")
		after, remaining, hasNext := strings.Cut(masked, "\n")
		if more != hasNext {
			return nil, nil, false
		}
		if before != after {
			lines = append(lines, n)
		}
		original, masked = rest, remaining
	}
	return issues, lines, true
}
