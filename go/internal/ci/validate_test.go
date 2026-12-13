package ci

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/foomo/walker/go/internal/demoshop"
	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidatePagesDetectsGroup(t *testing.T) {
	srv := demoServer(t)
	root := loadRoot(t, demoshop.ShapesDir())
	got := ValidatePages(t.Context(), root, []string{srv.URL + "/"}, ValidateOptions{GroupHeader: demoshop.GroupHeader})
	require.Len(t, got, 1)
	assert.Equal(t, StateValidated, got[0].State, got[0].Reason)
	assert.Equal(t, "index", got[0].Group)
	assert.Equal(t, 200, got[0].Status)
	assert.Equal(t, srv.URL+"/", got[0].URL)
	assert.NotNil(t, got[0].Report)
}

func TestValidatePagesGroupFlagWins(t *testing.T) {
	srv := demoServer(t)
	root := loadRoot(t, demoshop.ShapesDir())
	got := ValidatePages(t.Context(), root, []string{srv.URL + "/"}, ValidateOptions{Group: "product", GroupHeader: demoshop.GroupHeader})
	assert.Equal(t, StateValidated, got[0].State, got[0].Reason)
	assert.Equal(t, "product", got[0].Group)
	assert.Equal(t, "product", got[0].Report.Group)
}

func TestValidatePagesNoHeaderIsDefault(t *testing.T) {
	srv := demoServer(t)
	root := loadRoot(t, demoshop.ShapesDir())
	got := ValidatePages(t.Context(), root, []string{srv.URL + "/"}, ValidateOptions{})
	assert.Equal(t, StateValidated, got[0].State, got[0].Reason)
	assert.Equal(t, "default", got[0].Group)
}

func TestValidatePagesErrors(t *testing.T) {
	srv := demoServer(t)
	root := loadRoot(t, demoshop.ShapesDir())
	missingFile := filepath.Join(t.TempDir(), "missing.html")

	tests := []struct {
		name   string
		target string
		status int
		reason string
	}{
		{"404", srv.URL + "/nope", 404, "404"},
		{"unreachable", "http://127.0.0.1:1/", 0, ""},
		{"missing file", missingFile, 0, "missing.html"},
		{"not html", srv.URL + "/static/style.css", 200, "html"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ValidatePages(t.Context(), root, []string{tt.target}, ValidateOptions{})
			assert.Equal(t, StateError, got[0].State)
			assert.Equal(t, tt.status, got[0].Status)
			assert.Contains(t, got[0].Reason, tt.reason)
			assert.NotEmpty(t, got[0].Reason)
			assert.Nil(t, got[0].Report)
		})
	}
}

func TestValidatePagesNoShapeForGroup(t *testing.T) {
	srv := demoServer(t)
	root := loadRoot(t, groupOnlyShapeRoot(t))
	got := ValidatePages(t.Context(), root, []string{srv.URL + "/"}, ValidateOptions{GroupHeader: demoshop.GroupHeader})
	assert.Equal(t, StateError, got[0].State)
	assert.Equal(t, "index", got[0].Group)
	assert.Contains(t, got[0].Reason, "index")
}

func TestValidatePagesFile(t *testing.T) {
	srv := demoServer(t)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/", nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "index.html")
	require.NoError(t, os.WriteFile(file, body, 0o644))

	root := loadRoot(t, demoshop.ShapesDir())
	got := ValidatePages(t.Context(), root, []string{file}, ValidateOptions{Group: "index"})
	assert.Equal(t, StateValidated, got[0].State, got[0].Reason)
	assert.Equal(t, "index", got[0].Group)
	assert.Equal(t, 0, got[0].Status)
}

func TestValidatePagesFindings(t *testing.T) {
	srv := demoServer(t)
	root := loadRoot(t, failingShapeRoot(t))
	got := ValidatePages(t.Context(), root, []string{srv.URL + "/"}, ValidateOptions{})
	require.Equal(t, StateValidated, got[0].State, got[0].Reason)
	assert.Positive(t, got[0].Report.Count(semanticshape.SeverityError))
}

func TestValidatePagesHeadersAndAgent(t *testing.T) {
	var agent string
	demo := demoHandler(t)
	srv := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent = r.UserAgent()
		if r.Header.Get("Authorization") != "Bearer x" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		demo.ServeHTTP(w, r)
	}))
	root := loadRoot(t, demoshop.ShapesDir())

	denied := ValidatePages(t.Context(), root, []string{srv.URL + "/"}, ValidateOptions{})
	assert.Equal(t, StateError, denied[0].State)
	assert.Equal(t, 401, denied[0].Status)
	assert.Equal(t, "foomo-walker", agent)

	headers := http.Header{}
	headers.Set("Authorization", "Bearer x")
	allowed := ValidatePages(t.Context(), root, []string{srv.URL + "/"}, ValidateOptions{Headers: headers, Agent: "ci-bot"})
	assert.Equal(t, StateValidated, allowed[0].State, allowed[0].Reason)
	assert.Equal(t, "ci-bot", agent)
}

func TestValidatePagesTimeout(t *testing.T) {
	srv := serve(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	root := loadRoot(t, demoshop.ShapesDir())
	start := time.Now()
	got := ValidatePages(t.Context(), root, []string{srv.URL + "/"}, ValidateOptions{Timeout: 100 * time.Millisecond})
	assert.Equal(t, StateError, got[0].State)
	assert.Less(t, time.Since(start), 3*time.Second)
}

func TestValidatePagesOrderAndConcurrency(t *testing.T) {
	srv := demoServer(t)
	root := loadRoot(t, demoshop.ShapesDir())
	var targets []string
	for i := range 20 {
		if i%2 == 0 {
			targets = append(targets, fmt.Sprintf("%s/?n=%d", srv.URL, i))
		} else {
			targets = append(targets, fmt.Sprintf("%s/static/style.css?n=%d", srv.URL, i))
		}
	}
	got := ValidatePages(t.Context(), root, targets, ValidateOptions{Concurrency: 3})
	require.Len(t, got, 20)
	for i, r := range got {
		assert.Equal(t, targets[i], r.URL)
		if i%2 == 0 {
			assert.Equal(t, StateValidated, r.State, r.Reason)
		} else {
			assert.Equal(t, StateError, r.State)
		}
	}
}

func TestValidatePagesGroupHeaderSlash(t *testing.T) {
	demo := demoHandler(t)
	srv := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("x-group", "shop/")
		demo.ServeHTTP(w, r)
	}))
	root := loadRoot(t, demoshop.ShapesDir())
	got := ValidatePages(t.Context(), root, []string{srv.URL + "/"}, ValidateOptions{GroupHeader: "x-group"})
	assert.Equal(t, StateValidated, got[0].State, got[0].Reason)
	assert.Equal(t, "shop/index", got[0].Group)
}
