// irdump prints what the extractor found in a repository. A development aid.
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/discover"
)

func main() {
	svcs, _, err := discover.Scan(os.Args[1], discover.Options{MaxFileBytes: 1 << 20})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, s := range svcs {
		fmt.Printf("== service %s (%s) dir=%q\n", s.Name, s.Language, s.Dir)
		for _, f := range s.Files {
			fmt.Printf("  file %s vars=%v routes=%v\n", f.Rel, f.Vars, f.RouteRefs)
			for _, im := range f.Imports {
				fmt.Printf("    import %q names=%v alias=%q\n", im.Source, im.Names, im.Alias)
			}
			for _, c := range f.Classes {
				fmt.Printf("    class %s bases=%v fields=%v deco=%v iface=%v\n", c.Name, c.Bases, c.Fields, c.Decorators, c.Interface)
			}
			for _, fn := range f.Funcs {
				fmt.Printf("    func %s.%s:%d deco=%v vars=%v route=%s %s consumes=%v unknown=%v loops=%v\n", fn.Class, fn.Name, fn.Line, fn.Decorators, fn.Vars, fn.RouteMethod, fn.RoutePath, fn.Consumes, fn.Unknown, fn.Loops)
				for _, c := range fn.Calls {
					fmt.Printf("      call %s | recv=%q mult=%s fb=%v cb=%v strs=%q args=%s\n", c.Name, c.Recv, c.Mult, c.Fallback, c.Callback, c.Strings, clip(strings.Join(c.Args, ", ")))
				}
			}
		}
	}
}

func clip(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 70 {
		return s[:70] + "…"
	}
	return s
}
