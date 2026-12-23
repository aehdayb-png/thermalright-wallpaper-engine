package ui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func TestEmbeddedPageStaticSelectorsExist(t *testing.T) {
	var page strings.Builder
	for i := 1; i <= 4; i++ {
		part, err := webFS.ReadFile(fmt.Sprintf("web/index.part%02d.html", i))
		if err != nil {
			t.Fatalf("read embedded page part %d: %v", i, err)
		}
		page.Write(part)
	}
	html := page.String()
	idRE := regexp.MustCompile(`\bid=["']([^"']+)["']`)
	selectorRE := regexp.MustCompile(`\$\(['"]#([A-Za-z][A-Za-z0-9_-]*)['"]\)`)
	ids := make(map[string]bool)
	for _, match := range idRE.FindAllStringSubmatch(html, -1) {
		ids[match[1]] = true
	}
	for _, match := range selectorRE.FindAllStringSubmatch(html, -1) {
		if !ids[match[1]] {
			t.Errorf("page script selects #%s, but no element has that id", match[1])
		}
	}
}
