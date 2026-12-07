package secrets

import (
	"regexp"
	"sort"
	"strings"
)

var endPrivateKeyRe = regexp.MustCompile(`-----END (?:RSA |EC |OPENSSH |PGP )?PRIVATE KEY-----`)

// MaskPrivateKeyBlocks replaces every line of each private key block in text
// with ***, preserving line count so positions stay aligned with the source.
// The detector only matches the BEGIN marker, but everything through the END
// marker is key material; a block truncated before its END marker is redacted
// to the end of the text because there is no safe way to tell where the key
// body stops.
func MaskPrivateKeyBlocks(text string) string {
	if !privateKeyRe.MatchString(text) {
		return text
	}
	lines := strings.SplitAfter(text, "\n")
	inBlock := false
	for i, line := range lines {
		switch {
		case inBlock:
			lines[i] = redactLine(line)
			if endPrivateKeyRe.MatchString(line) {
				inBlock = false
			}
		case privateKeyRe.MatchString(line):
			lines[i] = redactLine(line)
			if !endPrivateKeyRe.MatchString(line) {
				inBlock = true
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
	matches := detect([]byte(text))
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
