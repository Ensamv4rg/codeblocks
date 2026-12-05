// tsdump prints a file's syntax tree with field names. A development aid.
package main

import (
	"fmt"
	"os"
	"strings"

	ts "github.com/tree-sitter/go-tree-sitter"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/lang"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: tsdump FILE")
		os.Exit(2)
	}
	path := os.Args[1]
	src, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	p := ts.NewParser()
	defer p.Close()
	if err := p.SetLanguage(lang.Grammar(lang.ForPath(path), path)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	tree := p.Parse(src, nil)
	defer tree.Close()
	dump(tree.RootNode(), src, "", 0)
}

func dump(n *ts.Node, src []byte, field string, depth int) {
	if !n.IsNamed() {
		return
	}
	text := ""
	if n.ChildCount() == 0 {
		text = " " + strings.TrimSpace(n.Utf8Text(src))
	}
	if field != "" {
		field += ": "
	}
	fmt.Printf("%s%s%s%s\n", strings.Repeat("  ", depth), field, n.Kind(), text)
	for i := uint(0); i < n.ChildCount(); i++ {
		dump(n.Child(i), src, n.FieldNameForChild(uint32(i)), depth+1)
	}
}
