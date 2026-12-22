package middleware

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/go-shiori/shiori/internal/http/webcontext"
	"github.com/go-shiori/shiori/internal/testutil"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

// A single LoggingMiddleware is shared by every route, so concurrent requests
// must not share state. Run with -race to catch regressions.
func TestLoggingMiddlewareConcurrent(t *testing.T) {
	_, deps := testutil.GetTestConfigurationAndDependencies(t, t.Context(), logrus.New())
	m := NewLoggingMiddleware()

	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			c := webcontext.NewWebContext(w, r)
			require.NoError(t, m.OnRequest(deps, c))
			require.NotNil(t, findLoggingWriter(c.ResponseWriter()))
			require.NoError(t, m.OnResponse(deps, c))
		}()
	}
	wg.Wait()
}
