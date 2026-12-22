package middleware

import (
	"net/http"
	"time"

	"github.com/go-shiori/shiori/internal/model"
	"github.com/sirupsen/logrus"
)

var _ model.HttpMiddleware = &LoggingMiddleware{}

// LoggingMiddleware is a middleware that logs the request and response.
// A single instance is shared by all requests, so per-request state must not
// live in the struct. The start time is carried by the wrapped response writer.
type LoggingMiddleware struct{}

// loggingResponseWriter keeps per-request data for the logging middleware.
type loggingResponseWriter struct {
	http.ResponseWriter
	startTime time.Time
}

// Unwrap lets http.ResponseController reach the original writer.
func (w *loggingResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (m *LoggingMiddleware) OnRequest(deps model.Dependencies, c model.WebContext) error {
	c.SetResponseWriter(&loggingResponseWriter{
		ResponseWriter: c.ResponseWriter(),
		startTime:      time.Now(),
	})
	return nil
}

func (m *LoggingMiddleware) OnResponse(deps model.Dependencies, c model.WebContext) error {
	fields := logrus.Fields{
		"path":       c.Request().URL.Path,
		"request_id": c.GetRequestID(),
	}
	if w := findLoggingWriter(c.ResponseWriter()); w != nil {
		fields["duration"] = time.Since(w.startTime)
	}
	deps.Logger().WithFields(fields).Info("request completed")
	return nil
}

// findLoggingWriter walks the Unwrap chain in case a later middleware wrapped the writer again.
func findLoggingWriter(w http.ResponseWriter) *loggingResponseWriter {
	for w != nil {
		if lw, ok := w.(*loggingResponseWriter); ok {
			return lw
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return nil
		}
		w = u.Unwrap()
	}
	return nil
}

func NewLoggingMiddleware() *LoggingMiddleware {
	return &LoggingMiddleware{}
}
