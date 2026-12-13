package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/foomo/walker/go/internal/semanticshape"
)

// handler serves a method. A request is answered with the result or with the
// error: a *responseError as it is, any other as an internal error.
type handler func(params json.RawMessage) (any, error)

// server is a language server for semantic shape files. It only works on
// *.semanticshape.html files inside a shape root - a directory with groups/ or
// default.semanticshape.html - and leaves every other html file alone.
type server struct {
	conn     *conn
	handlers map[string]handler
	// shuttingDown is set by shutdown, exit is an error without it
	shuttingDown bool
	// docs are the open documents by uri
	docs map[string]string
	// published are the uris with diagnostics by shape root
	published map[string]map[string]bool

	elements     map[string]semanticshape.VocabularyElement
	elementRules []semanticshape.VocabularyAttribute
	valueRules   []semanticshape.VocabularyAttribute
}

func newServer(c *conn) *server {
	language := semanticshape.Vocabulary()
	s := &server{
		conn:         c,
		docs:         map[string]string{},
		published:    map[string]map[string]bool{},
		elements:     map[string]semanticshape.VocabularyElement{},
		elementRules: language.ElementRules,
		valueRules:   language.ValueRules,
	}
	for _, e := range language.Elements {
		s.elements[e.Name] = e
	}
	s.handlers = map[string]handler{
		"initialize":              s.initialize,
		"shutdown":                s.shutdown,
		"textDocument/didOpen":    s.didOpen,
		"textDocument/didChange":  s.didChange,
		"textDocument/didSave":    s.didSave,
		"textDocument/didClose":   s.didClose,
		"textDocument/completion": s.completion,
		"textDocument/hover":      s.hover,
	}
	return s
}

// run serves until exit - errors of single requests are answered, not fatal
func (s *server) run() error {
	for {
		var req request
		if err := s.conn.read(&req); err != nil {
			return err
		}
		if req.Method == "exit" {
			if !s.shuttingDown {
				return errors.New("exit without shutdown")
			}
			return nil
		}
		if err := s.serve(&req); err != nil {
			return err
		}
	}
}

// serve handles one message and answers it if it is a request, the error is
// one of the connection
func (s *server) serve(req *request) error {
	isRequest := len(req.ID) > 0
	handle, ok := s.handlers[req.Method]
	if !ok {
		if isRequest && req.Method != "" {
			return s.conn.fail(req.ID, &responseError{Code: codeMethodNotFound, Message: "method not found: " + req.Method})
		}
		return nil
	}
	result, err := handle(req.Params)
	switch {
	case !isRequest:
		return nil
	case err != nil:
		if failure, ok := errors.AsType[*responseError](err); ok {
			return s.conn.fail(req.ID, failure)
		}
		return s.conn.fail(req.ID, &responseError{Code: codeInternalError, Message: err.Error()})
	}
	return s.conn.reply(req.ID, result)
}

// decode reads the params of a method, a request with params that do not
// parse is answered with invalid params
func decode[T any](params json.RawMessage) (T, error) {
	var p T
	if err := json.Unmarshal(params, &p); err != nil {
		return p, &responseError{Code: codeInvalidParams, Message: "invalid params: " + err.Error()}
	}
	return p, nil
}

func (s *server) initialize(json.RawMessage) (any, error) {
	return initializeResult{
		Capabilities: serverCapabilities{
			TextDocumentSync:   textDocumentSyncOptions{OpenClose: true, Change: syncFull},
			CompletionProvider: completionOptions{TriggerCharacters: []string{"<", ":", "\"", "/", "-"}},
			HoverProvider:      true,
		},
		ServerInfo: serverInfo{Name: "semanticshape-lsp"},
	}, nil
}

func (s *server) shutdown(json.RawMessage) (any, error) {
	s.shuttingDown = true
	return nil, nil
}

func (s *server) didOpen(params json.RawMessage) (any, error) {
	p, err := decode[didOpenParams](params)
	if err != nil {
		return nil, err
	}
	s.docs[p.TextDocument.URI] = p.TextDocument.Text
	s.lint(p.TextDocument.URI)
	return nil, nil
}

func (s *server) didChange(params json.RawMessage) (any, error) {
	p, err := decode[didChangeParams](params)
	if err != nil {
		return nil, err
	}
	if len(p.ContentChanges) > 0 {
		// full sync - the last change is the whole document
		s.docs[p.TextDocument.URI] = p.ContentChanges[len(p.ContentChanges)-1].Text
		s.lint(p.TextDocument.URI)
	}
	return nil, nil
}

func (s *server) didSave(params json.RawMessage) (any, error) {
	p, err := decode[textDocumentParams](params)
	if err != nil {
		return nil, err
	}
	s.lint(p.TextDocument.URI)
	return nil, nil
}

func (s *server) didClose(params json.RawMessage) (any, error) {
	p, err := decode[textDocumentParams](params)
	if err != nil {
		return nil, err
	}
	delete(s.docs, p.TextDocument.URI)
	s.lint(p.TextDocument.URI)
	return nil, nil
}

func (s *server) completion(params json.RawMessage) (any, error) {
	p, err := decode[textDocumentPositionParams](params)
	if err != nil {
		return nil, err
	}
	return s.complete(p.TextDocument.URI, p.Position), nil
}

func (s *server) hover(params json.RawMessage) (any, error) {
	p, err := decode[textDocumentPositionParams](params)
	if err != nil {
		return nil, err
	}
	return s.explain(p.TextDocument.URI, p.Position), nil
}

func uriToPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	return filepath.FromSlash(u.Path)
}

func pathToURI(p string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(p)}).String()
}

// shapeRoot is the closest directory above a shape file with groups/ or
// default.semanticshape.html - "" for any other file
func shapeRoot(file string) string {
	if !strings.HasSuffix(file, semanticshape.FileSuffix) {
		return ""
	}
	for dir := filepath.Dir(file); ; dir = filepath.Dir(dir) {
		if info, err := os.Stat(filepath.Join(dir, "groups")); err == nil && info.IsDir() {
			return dir
		}
		if _, err := os.Stat(filepath.Join(dir, "default"+semanticshape.FileSuffix)); err == nil {
			return dir
		}
		if parent := filepath.Dir(dir); parent == dir {
			return ""
		}
	}
}

// lint loads the shape root of the document with all open documents and
// publishes the lint errors of every file in it
func (s *server) lint(uri string) {
	file := uriToPath(uri)
	root := shapeRoot(file)
	if file == "" || root == "" {
		return
	}
	overlay := map[string][]byte{}
	for docURI, text := range s.docs {
		if p := uriToPath(docURI); p != "" && strings.HasPrefix(p, root+string(filepath.Separator)) {
			overlay[p] = []byte(text)
		}
	}
	byURI := map[string][]diagnostic{}
	_, err := semanticshape.LoadRootOverlay(root, overlay)
	if lintErrors, ok := errors.AsType[semanticshape.LintErrors](err); ok {
		for _, e := range lintErrors {
			p := filepath.Join(root, filepath.FromSlash(e.File))
			text, ok := overlay[p]
			if !ok {
				text, _ = os.ReadFile(p)
			}
			fileURI := pathToURI(p)
			byURI[fileURI] = append(byURI[fileURI], diagnostic{
				Range:    lineRange(string(text), e.Line),
				Severity: severityError,
				Source:   "semanticshape",
				Message:  e.Message,
			})
		}
	} else if err != nil {
		byURI[uri] = append(byURI[uri], diagnostic{Severity: severityError, Source: "semanticshape", Message: err.Error()})
	}
	previous := s.published[root]
	current := map[string]bool{}
	for fileURI, diagnostics := range byURI {
		current[fileURI] = true
		s.publish(fileURI, diagnostics)
	}
	for fileURI := range previous {
		if !current[fileURI] {
			s.publish(fileURI, []diagnostic{})
		}
	}
	s.published[root] = current
}

func (s *server) publish(uri string, diagnostics []diagnostic) {
	_ = s.conn.notify("textDocument/publishDiagnostics", publishDiagnosticsParams{URI: uri, Diagnostics: diagnostics})
}

func markdown(value string) *markupContent {
	if value == "" {
		return nil
	}
	return &markupContent{Kind: "markdown", Value: value}
}

// complete offers val:* elements, their attributes, the val: rules of html
// elements and attribute values - all only inside shape roots
func (s *server) complete(uri string, pos position) []completionItem {
	file := uriToPath(uri)
	root := shapeRoot(file)
	text, ok := s.docs[uri]
	if root == "" || !ok {
		return []completionItem{}
	}
	off := offset(text, pos)
	cursor := contextAt(text, off)
	replace := textRange{Start: positionOf(text, cursor.prefixStart), End: pos}
	items := []completionItem{}
	switch cursor.kind {
	case contextTagName:
		for _, name := range slices.Sorted(maps.Keys(s.elements)) {
			e := s.elements[name]
			items = append(items, completionItem{
				Label:            name,
				Kind:             completionKindStruct,
				Documentation:    markdown(e.Doc),
				InsertTextFormat: insertTextSnippet,
				TextEdit:         &textEdit{Range: replace, NewText: elementSnippet(e)},
			})
		}
	case contextAttributeName:
		for _, a := range s.attributesOf(cursor.tag) {
			items = append(items, completionItem{
				Label:            a.Name,
				Kind:             completionKindProperty,
				Documentation:    markdown(a.Doc),
				InsertTextFormat: insertTextSnippet,
				TextEdit:         &textEdit{Range: replace, NewText: attributeSnippet(a)},
			})
		}
	case contextAttributeValue:
		items = s.completeValue(cursor, root, file, text, pos)
	}
	return items
}

// attributesOf are the attributes a tag can take: those of a val:* element,
// or the val: rules of an html element
func (s *server) attributesOf(tag string) []semanticshape.VocabularyAttribute {
	if e, ok := s.elements[tag]; ok {
		return e.Attributes
	}
	if strings.HasPrefix(tag, "val:") {
		return nil
	}
	return s.elementRules
}

func elementSnippet(e semanticshape.VocabularyElement) string {
	attrs := ""
	// the first structural attribute is the one an element is written with -
	// settings have only optional ones
	if len(e.Attributes) > 0 && e.Attributes[0].Structural && e.Name != "val:settings" {
		attrs = " " + e.Attributes[0].Name + `="$1"`
	}
	if e.HasChildren {
		return e.Name + attrs + ">\n\t$0\n</" + e.Name + ">"
	}
	return e.Name + attrs + " $0/>"
}

func attributeSnippet(a semanticshape.VocabularyAttribute) string {
	switch {
	case a.Boolean:
		return a.Name
	case strings.HasSuffix(a.Name, "attr-"):
		return a.Name + `${1:content}="$2"`
	case len(a.Values) > 0:
		return a.Name + `="${1|` + strings.Join(a.Values, ",") + `|}"`
	}
	return a.Name + `="$1"`
}

func (s *server) completeValue(cursor completionContext, root, file, text string, pos position) []completionItem {
	items := []completionItem{}
	name := strings.TrimPrefix(cursor.attribute, "val:")
	add := func(label, doc string, kind int, prefixStart int) {
		items = append(items, completionItem{
			Label:         label,
			Kind:          kind,
			Documentation: markdown(doc),
			TextEdit:      &textEdit{Range: textRange{Start: positionOf(text, prefixStart), End: pos}, NewText: label},
		})
	}
	switch {
	case name == "path" && (cursor.tag == "val:include" || cursor.tag == "val:comp"):
		for _, p := range shapeFiles(root, file) {
			add(p, "", completionKindFile, cursor.prefixStart)
		}
	case strings.HasPrefix(name, "attr-") || name == "attr" || name == "value":
		// rule lists: complete the rule after the last ;
		ruleStart := cursor.prefixStart
		if i := strings.LastIndex(cursor.prefix, ";"); i >= 0 {
			ruleStart += i + 1
			for ruleStart < len(text) && text[ruleStart] == ' ' {
				ruleStart++
			}
		}
		for _, r := range s.valueRules {
			add(r.Name, r.Doc, completionKindValue, ruleStart)
		}
	case name == "for" && cursor.tag == "val:wildcard":
		add("div, span", "Skip layout wrappers.", completionKindValue, cursor.prefixStart)
		add("*", "Skip any element.", completionKindValue, cursor.prefixStart)
	default:
		for _, a := range s.attributesOf(cursor.tag) {
			if strings.TrimPrefix(a.Name, "val:") == name {
				for _, v := range a.Values {
					add(v, "", completionKindValue, cursor.prefixStart)
				}
			}
		}
	}
	return items
}

// shapeFiles are the files of a shape root as val:include and val:comp
// paths: root relative with a leading /, without .semanticshape.html - the
// file itself is left out, and so is what can not be read
func shapeFiles(root, self string) []string {
	var paths []string
	_ = semanticshape.WalkFiles(root, func(p string, _ fs.DirEntry, err error) error {
		if err != nil || p == self {
			return nil
		}
		rel, errRel := filepath.Rel(root, p)
		if errRel == nil {
			paths = append(paths, "/"+strings.TrimSuffix(filepath.ToSlash(rel), semanticshape.FileSuffix))
		}
		return nil
	})
	return paths
}

// explain is the hover of val:* elements and rule attributes, nil for
// anything else
func (s *server) explain(uri string, pos position) *hoverResult {
	text, ok := s.docs[uri]
	if !ok || shapeRoot(uriToPath(uri)) == "" {
		return nil
	}
	off := offset(text, pos)
	word, start := wordAt(text, off)
	if word == "" {
		return nil
	}
	result := func(doc string) *hoverResult {
		return &hoverResult{
			Contents: markupContent{Kind: "markdown", Value: doc},
			Range:    textRange{Start: positionOf(text, start), End: positionOf(text, start+len(word))},
		}
	}
	if e, ok := s.elements[word]; ok {
		return result("**" + e.Name + "**\n\n" + e.Doc)
	}
	cursor := contextAt(text, start)
	if cursor.kind == contextNone || cursor.kind == contextTagName {
		return nil
	}
	for _, a := range s.attributesOf(cursor.tag) {
		if a.Name == word || (strings.HasSuffix(a.Name, "attr-") && strings.HasPrefix(word, a.Name)) {
			doc := a.Doc
			if len(a.Values) > 0 {
				doc += "\n\nValues: `" + strings.Join(a.Values, "`, `") + "`"
			}
			return result("**" + word + "**\n\n" + doc)
		}
	}
	return nil
}
