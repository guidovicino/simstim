package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"net/http"
	"strings"
)

// Fonts and theme stylesheets are served under names that include a hash
// of their content, so browsers can keep them forever.
const immutable = "public, max-age=31536000, immutable"

//go:embed fonts/*.woff2
var fontFiles embed.FS

// font is one choice in the font preference.
type font struct {
	ID     string // as stored in the prefs cookie
	Label  string
	Family string // @font-face family name; empty for the system font
	Stack  string // the CSS font-family value
	Files  [2]string
}

var fonts = []font{
	{ID: "system", Label: "System", Stack: `system-ui, sans-serif`},
	{ID: "inter", Label: "Inter", Family: "Inter", Stack: `"Inter", system-ui, sans-serif`,
		Files: [2]string{"Inter-Regular.woff2", "Inter-Bold.woff2"}},
	{ID: "ia-writer-quattro", Label: "iA Writer Quattro", Family: "iA Writer Quattro S", Stack: `"iA Writer Quattro S", system-ui, sans-serif`,
		Files: [2]string{"iAWriterQuattroS-Regular.woff2", "iAWriterQuattroS-Bold.woff2"}},
	{ID: "ibm-plex-serif", Label: "IBM Plex Serif", Family: "IBM Plex Serif", Stack: `"IBM Plex Serif", Georgia, serif`,
		Files: [2]string{"IBMPlexSerif-Regular-Latin1.woff2", "IBMPlexSerif-Bold-Latin1.woff2"}},
	{ID: "jetbrains-mono", Label: "JetBrains Mono", Family: "JetBrains Mono", Stack: `"JetBrains Mono", ui-monospace, monospace`,
		Files: [2]string{"JetBrainsMono-Regular.woff2", "JetBrainsMono-Bold.woff2"}},
}

// asset is a file served under a hashed name.
type asset struct {
	body        []byte
	contentType string
}

// fontAssets maps "fonts/<name>-<hash>.woff2" to the file; fontCSS declares
// every font face and the font-family for each choice. Faces cost nothing
// until a page uses them.
var fontAssets, fontCSS = buildFonts()

func buildFonts() (map[string]asset, template.CSS) {
	assets := make(map[string]asset)
	var css strings.Builder
	for _, f := range fonts {
		fmt.Fprintf(&css, ":root[data-font=%s]{--font:%s}\n", f.ID, f.Stack)
		if f.Family == "" {
			continue
		}
		for i, file := range f.Files {
			body, err := fontFiles.ReadFile("fonts/" + file)
			if err != nil {
				panic(err)
			}
			sum := sha256.Sum256(body)
			href := "fonts/" + strings.TrimSuffix(file, ".woff2") + "-" + hex.EncodeToString(sum[:5]) + ".woff2"
			assets[href] = asset{body: body, contentType: "font/woff2"}
			weight := []int{400, 700}[i]
			fmt.Fprintf(&css, "@font-face{font-family:%q;font-weight:%d;font-style:normal;font-display:swap;src:url(%s) format(\"woff2\")}\n", f.Family, weight, href)
		}
	}
	return assets, template.CSS(css.String())
}

// serveAsset writes a hashed asset with a long cache lifetime.
func serveAsset(w http.ResponseWriter, a asset) {
	w.Header().Set("Content-Type", a.contentType)
	w.Header().Set("Cache-Control", immutable)
	w.Write(a.body)
}
