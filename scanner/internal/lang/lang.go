// Package lang maps file extensions to tree-sitter grammars.
package lang

import (
	"path/filepath"
	"strings"

	ts "github.com/tree-sitter/go-tree-sitter"
	csharp "github.com/tree-sitter/tree-sitter-c-sharp/bindings/go"
	cpp "github.com/tree-sitter/tree-sitter-cpp/bindings/go"
	dart "github.com/tree-sitter/tree-sitter-dart/bindings/go"
	golang "github.com/tree-sitter/tree-sitter-go/bindings/go"
	java "github.com/tree-sitter/tree-sitter-java/bindings/go"
	javascript "github.com/tree-sitter/tree-sitter-javascript/bindings/go"
	python "github.com/tree-sitter/tree-sitter-python/bindings/go"
	rust "github.com/tree-sitter/tree-sitter-rust/bindings/go"
	typescript "github.com/tree-sitter/tree-sitter-typescript/bindings/go"
)

// ID names a supported language.
type ID string

const (
	Python     ID = "python"
	Java       ID = "java"
	CSharp     ID = "csharp"
	Cpp        ID = "cpp"
	JavaScript ID = "javascript"
	TypeScript ID = "typescript"
	Go         ID = "go"
	Rust       ID = "rust"
	Dart       ID = "dart"
)

// DisplayName is what the viewer shows next to a service.
func (id ID) DisplayName() string {
	switch id {
	case Python:
		return "Python"
	case Java:
		return "Java"
	case CSharp:
		return "C#"
	case Cpp:
		return "C++"
	case JavaScript:
		return "JavaScript"
	case TypeScript:
		return "TypeScript"
	case Go:
		return "Go"
	case Rust:
		return "Rust"
	case Dart:
		return "Dart"
	}
	return string(id)
}

var byExt = map[string]ID{
	".py":   Python,
	".java": Java,
	".cs":   CSharp,
	".cpp":  Cpp, ".cc": Cpp, ".cxx": Cpp, ".hpp": Cpp, ".hh": Cpp, ".hxx": Cpp, ".h": Cpp,
	".js": JavaScript, ".mjs": JavaScript, ".cjs": JavaScript, ".jsx": JavaScript,
	".ts": TypeScript, ".mts": TypeScript, ".cts": TypeScript, ".tsx": TypeScript,
	".go":   Go,
	".rs":   Rust,
	".dart": Dart,
}

// ForPath returns the language of a file, or "" if unsupported.
func ForPath(path string) ID {
	return byExt[strings.ToLower(filepath.Ext(path))]
}

// Grammar returns the tree-sitter grammar for a file.
func Grammar(id ID, path string) *ts.Language {
	switch id {
	case Python:
		return ts.NewLanguage(python.Language())
	case Java:
		return ts.NewLanguage(java.Language())
	case CSharp:
		return ts.NewLanguage(csharp.Language())
	case Cpp:
		return ts.NewLanguage(cpp.Language())
	case JavaScript:
		return ts.NewLanguage(javascript.Language())
	case TypeScript:
		if strings.EqualFold(filepath.Ext(path), ".tsx") {
			return ts.NewLanguage(typescript.LanguageTSX())
		}
		return ts.NewLanguage(typescript.LanguageTypescript())
	case Go:
		return ts.NewLanguage(golang.Language())
	case Rust:
		return ts.NewLanguage(rust.Language())
	case Dart:
		return ts.NewLanguage(dart.Language())
	}
	return nil
}
