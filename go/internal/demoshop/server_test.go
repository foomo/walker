package demoshop

import (
	"html/template"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRenderFailureIsAnError(t *testing.T) {
	s := &site{
		directory: &Directory{},
		templates: template.Must(template.New("").Parse(`{{define "broken"}}<p>half a page</p>{{.Missing}}{{end}}`)),
	}
	rec := httptest.NewRecorder()
	s.render(rec, http.StatusOK, "index", "broken", &page{})

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if body := rec.Body.String(); body == "" || body[0] == '<' {
		t.Errorf("the body starts with the half rendered page: %q", body)
	}
	if group := rec.Header().Get(GroupHeader); group != "" {
		t.Errorf("an error page reports the group %q", group)
	}
}

func TestRenderPage(t *testing.T) {
	handler, err := NewHandler(EmbeddedFiles(), false)
	if err != nil {
		t.Fatal(err)
	}
	for target, want := range map[string]struct {
		status int
		group  string
	}{
		"/":       {http.StatusOK, "index"},
		"/nope":   {http.StatusNotFound, ""},
		"/a/b/c/": {http.StatusNotFound, ""},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != want.status {
			t.Errorf("%s: status %d, want %d", target, rec.Code, want.status)
		}
		if group := rec.Header().Get(GroupHeader); group != want.group {
			t.Errorf("%s: group %q, want %q", target, group, want.group)
		}
		if contentType := rec.Header().Get("Content-Type"); contentType != "text/html; charset=utf-8" {
			t.Errorf("%s: content type %q", target, contentType)
		}
		if rec.Body.Len() == 0 {
			t.Errorf("%s: no body", target)
		}
	}
}
