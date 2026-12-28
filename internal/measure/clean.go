package measure

import (
	"regexp"
	"strings"
	"unicode"
)

const detailLimit = 200

// Clean makes the text of an error fit to store and to show: secrets and addresses of computers are left out,
// control characters are written out and the length is limited.
func Clean(text string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "***")
		}
	}

	text = regexp.MustCompile(`access_token=[^&"'\s]*`).ReplaceAllString(text, "access_token=***")
	text = regexp.MustCompile(`https?://\S+|wss?://\S+`).ReplaceAllString(text, "<address>")
	text = regexp.MustCompile(`(\d{1,3}\.){3}\d{1,3}|[0-9a-fA-F]{0,4}(:[0-9a-fA-F]{0,4}){2,7}`).ReplaceAllString(text, "<ip>")

	var builder strings.Builder

	for _, character := range text {
		switch {
		case character == '\n' || character == '\t':
			builder.WriteRune(' ')
		case unicode.IsControl(character) || !unicode.IsPrint(character):
			builder.WriteString("?")
		default:
			builder.WriteRune(character)
		}
	}

	cleaned := strings.TrimSpace(builder.String())
	if runes := []rune(cleaned); len(runes) > detailLimit {
		cleaned = string(runes[:detailLimit]) + "..."
	}

	return cleaned
}
