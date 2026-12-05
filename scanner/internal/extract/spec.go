package extract

import "github.com/Ensamv4rg/codeblocks/scanner/internal/lang"

// spec lists the syntax-tree node kinds that play each role in a language.
type spec struct {
	class, iface, fn, lambda, call, newExpr  set
	forEach, forC, while, compr, try, catch  set
	decorator, str, imports, skip, paramDecl set
	fieldDecl, localDecl, assign, heritage   set
}

type set map[string]bool

func mk(kinds ...string) set {
	s := set{}
	for _, k := range kinds {
		s[k] = true
	}
	return s
}

var jsLike = spec{
	class:     mk("class_declaration", "abstract_class_declaration", "class"),
	iface:     mk("interface_declaration"),
	fn:        mk("function_declaration", "generator_function_declaration", "method_definition"),
	lambda:    mk("arrow_function", "function_expression", "function", "generator_function"),
	call:      mk("call_expression"),
	newExpr:   mk("new_expression"),
	forEach:   mk("for_in_statement"),
	forC:      mk("for_statement"),
	while:     mk("while_statement", "do_statement"),
	compr:     mk(),
	try:       mk("try_statement"),
	catch:     mk("catch_clause"),
	decorator: mk("decorator"),
	str:       mk("string", "template_string"),
	imports:   mk("import_statement"),
	skip:      mk("comment"),
	paramDecl: mk("required_parameter", "optional_parameter"),
	fieldDecl: mk("public_field_definition", "field_definition", "property_signature"),
	localDecl: mk("variable_declarator"),
	assign:    mk("assignment_expression"),
	heritage:  mk("class_heritage", "extends_clause", "implements_clause", "extends_type_clause"),
}

var specs = map[lang.ID]*spec{
	lang.Python: {
		class:     mk("class_definition"),
		iface:     mk(),
		fn:        mk("function_definition"),
		lambda:    mk("lambda"),
		call:      mk("call"),
		newExpr:   mk(),
		forEach:   mk("for_statement"),
		forC:      mk(),
		while:     mk("while_statement"),
		compr:     mk("list_comprehension", "set_comprehension", "dictionary_comprehension", "generator_expression"),
		try:       mk("try_statement"),
		catch:     mk("except_clause", "except_group_clause"),
		decorator: mk("decorator"),
		str:       mk("string", "concatenated_string"),
		imports:   mk("import_statement", "import_from_statement"),
		skip:      mk("comment"),
		paramDecl: mk("typed_parameter", "typed_default_parameter"),
		fieldDecl: mk(),
		localDecl: mk(),
		assign:    mk("assignment"),
		heritage:  mk("argument_list"),
	},
	lang.Java: {
		class:     mk("class_declaration", "enum_declaration", "record_declaration"),
		iface:     mk("interface_declaration"),
		fn:        mk("method_declaration", "constructor_declaration"),
		lambda:    mk("lambda_expression"),
		call:      mk("method_invocation"),
		newExpr:   mk("object_creation_expression"),
		forEach:   mk("enhanced_for_statement"),
		forC:      mk("for_statement"),
		while:     mk("while_statement", "do_statement"),
		compr:     mk(),
		try:       mk("try_statement", "try_with_resources_statement"),
		catch:     mk("catch_clause"),
		decorator: mk("annotation", "marker_annotation"),
		str:       mk("string_literal", "text_block"),
		imports:   mk("import_declaration"),
		skip:      mk("line_comment", "block_comment"),
		paramDecl: mk("formal_parameter"),
		fieldDecl: mk("field_declaration"),
		localDecl: mk("local_variable_declaration"),
		assign:    mk(),
		heritage:  mk("superclass", "super_interfaces", "extends_interfaces"),
	},
	lang.CSharp: {
		class:     mk("class_declaration", "struct_declaration", "record_declaration", "record_struct_declaration"),
		iface:     mk("interface_declaration"),
		fn:        mk("method_declaration", "constructor_declaration", "local_function_statement"),
		lambda:    mk("lambda_expression", "anonymous_method_expression"),
		call:      mk("invocation_expression"),
		newExpr:   mk("object_creation_expression"),
		forEach:   mk("foreach_statement"),
		forC:      mk("for_statement"),
		while:     mk("while_statement", "do_statement"),
		compr:     mk(),
		try:       mk("try_statement"),
		catch:     mk("catch_clause"),
		decorator: mk("attribute_list"),
		str:       mk("string_literal", "verbatim_string_literal", "raw_string_literal", "interpolated_string_expression"),
		imports:   mk("using_directive"),
		skip:      mk("comment"),
		paramDecl: mk("parameter"),
		fieldDecl: mk("field_declaration", "property_declaration"),
		localDecl: mk("local_declaration_statement"),
		assign:    mk(),
		heritage:  mk("base_list"),
	},
	lang.Cpp: {
		class:     mk("class_specifier", "struct_specifier"),
		iface:     mk(),
		fn:        mk("function_definition"),
		lambda:    mk("lambda_expression"),
		call:      mk("call_expression"),
		newExpr:   mk("new_expression"),
		forEach:   mk("for_range_loop"),
		forC:      mk("for_statement"),
		while:     mk("while_statement", "do_statement"),
		compr:     mk(),
		try:       mk("try_statement"),
		catch:     mk("catch_clause"),
		decorator: mk(),
		str:       mk("string_literal", "raw_string_literal", "concatenated_string"),
		imports:   mk("preproc_include"),
		skip:      mk("comment"),
		paramDecl: mk("parameter_declaration", "optional_parameter_declaration"),
		fieldDecl: mk("field_declaration"),
		localDecl: mk("declaration"),
		assign:    mk(),
		heritage:  mk("base_class_clause"),
	},
	lang.JavaScript: &jsLike,
	lang.TypeScript: &jsLike,
}
