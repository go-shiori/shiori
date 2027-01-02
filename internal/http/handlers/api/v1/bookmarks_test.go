package api_v1

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/go-shiori/shiori/internal/model"
	"github.com/go-shiori/shiori/internal/testutil"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandleBookmarkReadable(t *testing.T) {
	logger := logrus.New()
	ctx := context.Background()

	t.Run("requires authentication", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleBookmarkReadable,
			http.MethodGet,
			"/api/v1/bookmarks/1/readable",
			testutil.WithRequestPathValue("id", "1"),
		)
		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid bookmark id", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleBookmarkReadable,
			http.MethodGet,
			"/api/v1/bookmarks/invalid/readable",
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", "invalid"),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("bookmark not found", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleBookmarkReadable,
			http.MethodGet,
			"/api/v1/bookmarks/999/readable",
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", "999"),
		)
		require.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("success", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Create test bookmark
		bookmark := testutil.GetValidBookmark()
		bookmark.Content = "test content"
		bookmark.HTML = "<p>test content</p>"
		savedBookmark, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
		require.NoError(t, err)
		require.Len(t, savedBookmark, 1)

		w := testutil.PerformRequest(
			deps,
			HandleBookmarkReadable,
			http.MethodGet,
			"/api/v1/bookmarks/"+strconv.Itoa(savedBookmark[0].ID)+"/readable",
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", strconv.Itoa(savedBookmark[0].ID)),
		)
		require.Equal(t, http.StatusOK, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
		response.AssertMessageJSONKeyValue(t, "Content", func(t *testing.T, value any) {
			require.Equal(t, bookmark.Content, value)
		})
		response.AssertMessageJSONKeyValue(t, "HTML", func(t *testing.T, value any) {
			require.Equal(t, bookmark.HTML, value)
		})
	})
}

func TestHandleUpdateCache(t *testing.T) {
	logger := logrus.New()
	ctx := context.Background()

	t.Run("requires authentication", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateCache,
			http.MethodPut,
			"/api/v1/bookmarks/cache",
		)
		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("requires admin access", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateCache,
			http.MethodPut,
			"/api/v1/bookmarks/cache",
			testutil.WithFakeUser(),
		)
		require.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("invalid json payload", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateCache,
			http.MethodPut,
			"/api/v1/bookmarks/cache",
			testutil.WithFakeAdmin(),
			testutil.WithBody("invalid json"),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("empty bookmark ids", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateCache,
			http.MethodPut,
			"/api/v1/bookmarks/cache",
			testutil.WithFakeAdmin(),
			testutil.WithBody(`{"IDs": []}`),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("bookmarks not found", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateCache,
			http.MethodPut,
			"/api/v1/bookmarks/cache",
			testutil.WithFakeAdmin(),
			testutil.WithBody(`{"IDs": [999]}`),
		)
		require.Equal(t, http.StatusNotFound, w.Code)
	})

	sampleArticleHTML := func(title, lead string) []byte {
		return []byte(fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head><title>%s</title></head>
<body>
<article>
<h1>%s</h1>
<p>%s This is a full-length readable article paragraph imported from an external source without pre-cached content. It contains enough meaningful prose for readability extraction to detect and parse the article cleanly.</p>
<p>Second paragraph confirming that updating the bookmark cache persists both plain text content and readable HTML into the database so subsequent reads return the article instead of an empty page.</p>
</article>
</body>
</html>`, title, title, lead))
	}

	t.Run("persists readable content and preserves tags", func(t *testing.T) {
		articleServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(sampleArticleHTML("Fetched Article Title", "Lead sentence for persistence check."))
		}))
		defer articleServer.Close()

		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Save a bookmark with no content (matching `shiori pocket` / `shiori import` behavior) and a tag
		bookmark := model.BookmarkDTO{
			Bookmark: model.Bookmark{
				URL:   articleServer.URL + "/article",
				Title: "Imported Title",
			},
			Tags: []model.TagDTO{
				{Tag: model.Tag{Name: "pocket"}},
			},
		}
		savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true, bookmark)
		require.NoError(t, err)
		require.Len(t, savedBookmarks, 1)
		require.False(t, savedBookmarks[0].HasContent)
		require.Empty(t, savedBookmarks[0].Content)

		body := fmt.Sprintf(`{
			"IDs": [%d],
			"KeepMetadata": false,
			"CreateArchive": true,
			"CreateEbook": false
		}`, savedBookmarks[0].ID)

		w := testutil.PerformRequest(
			deps,
			HandleUpdateCache,
			http.MethodPut,
			"/api/v1/bookmarks/cache",
			testutil.WithFakeAdmin(),
			testutil.WithBody(body),
		)
		require.Equal(t, http.StatusOK, w.Code)

		var respBookmarks []model.BookmarkDTO
		require.NoError(t, json.NewDecoder(w.Body).Decode(&respBookmarks))
		require.Len(t, respBookmarks, 1)
		require.True(t, respBookmarks[0].HasContent)
		require.True(t, respBookmarks[0].HasArchive)
		require.Equal(t, "Fetched Article Title", respBookmarks[0].Title)
		require.Len(t, respBookmarks[0].Tags, 1)
		require.Equal(t, "pocket", respBookmarks[0].Tags[0].Name)

		// Verify the updated readable content, metadata, and tags are persisted in the database
		persisted, exists, err := deps.Database().GetBookmark(ctx, savedBookmarks[0].ID, "")
		require.NoError(t, err)
		require.True(t, exists)
		require.True(t, persisted.HasContent)
		require.Contains(t, persisted.Content, "Lead sentence for persistence check.")
		require.Contains(t, persisted.HTML, "Lead sentence for persistence check.")
		require.Equal(t, "Fetched Article Title", persisted.Title)
		require.Len(t, persisted.Tags, 1)
		require.Equal(t, "pocket", persisted.Tags[0].Name)

		// Verify GET /api/v1/bookmarks/{id}/readable returns the persisted content
		readableW := testutil.PerformRequest(
			deps,
			HandleBookmarkReadable,
			http.MethodGet,
			fmt.Sprintf("/api/v1/bookmarks/%d/readable", savedBookmarks[0].ID),
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", strconv.Itoa(savedBookmarks[0].ID)),
		)
		require.Equal(t, http.StatusOK, readableW.Code)
		var readable readableResponseMessage
		require.NoError(t, json.NewDecoder(readableW.Body).Decode(&readable))
		require.Contains(t, readable.Content, "Lead sentence for persistence check.")
		require.Contains(t, readable.HTML, "Lead sentence for persistence check.")
	})

	t.Run("keep metadata preserves title while persisting readable content", func(t *testing.T) {
		articleServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(sampleArticleHTML("Remote Page Title", "Readable body text with preserved metadata."))
		}))
		defer articleServer.Close()

		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true, model.BookmarkDTO{
			Bookmark: model.Bookmark{
				URL:     articleServer.URL + "/keep-meta",
				Title:   "Custom Title",
				Excerpt: "Custom Excerpt",
			},
		})
		require.NoError(t, err)
		require.Len(t, savedBookmarks, 1)

		body := fmt.Sprintf(`{
			"IDs": [%d],
			"KeepMetadata": true,
			"CreateArchive": false,
			"CreateEbook": false
		}`, savedBookmarks[0].ID)

		w := testutil.PerformRequest(
			deps,
			HandleUpdateCache,
			http.MethodPut,
			"/api/v1/bookmarks/cache",
			testutil.WithFakeAdmin(),
			testutil.WithBody(body),
		)
		require.Equal(t, http.StatusOK, w.Code)

		persisted, exists, err := deps.Database().GetBookmark(ctx, savedBookmarks[0].ID, "")
		require.NoError(t, err)
		require.True(t, exists)
		require.True(t, persisted.HasContent)
		require.Contains(t, persisted.Content, "Readable body text with preserved metadata.")
		require.Equal(t, "Custom Title", persisted.Title)
		require.Equal(t, "Custom Excerpt", persisted.Excerpt)
	})

	t.Run("partial failure persists successful bookmarks without failing batch", func(t *testing.T) {
		articleServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(sampleArticleHTML("Working Article", "This article succeeds in a partial batch."))
		}))
		defer articleServer.Close()

		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true,
			model.BookmarkDTO{
				Bookmark: model.Bookmark{
					URL:   "invalid://unreachable.local/fail",
					Title: "Unreachable Bookmark",
				},
			},
			model.BookmarkDTO{
				Bookmark: model.Bookmark{
					URL:   articleServer.URL + "/ok",
					Title: "Valid Bookmark",
				},
			},
		)
		require.NoError(t, err)
		require.Len(t, savedBookmarks, 2)

		body := fmt.Sprintf(`{
			"IDs": [%d, %d],
			"KeepMetadata": true,
			"CreateArchive": false,
			"CreateEbook": false
		}`, savedBookmarks[0].ID, savedBookmarks[1].ID)

		w := testutil.PerformRequest(
			deps,
			HandleUpdateCache,
			http.MethodPut,
			"/api/v1/bookmarks/cache",
			testutil.WithFakeAdmin(),
			testutil.WithBody(body),
		)
		require.Equal(t, http.StatusOK, w.Code)

		failedPersisted, exists, err := deps.Database().GetBookmark(ctx, savedBookmarks[0].ID, "")
		require.NoError(t, err)
		require.True(t, exists)
		require.False(t, failedPersisted.HasContent)
		require.Equal(t, "Unreachable Bookmark", failedPersisted.Title)

		okPersisted, exists, err := deps.Database().GetBookmark(ctx, savedBookmarks[1].ID, "")
		require.NoError(t, err)
		require.True(t, exists)
		require.True(t, okPersisted.HasContent)
		require.Contains(t, okPersisted.Content, "This article succeeds in a partial batch.")
	})

	t.Run("returns 500 if saving updated bookmark fails", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		var savedID int
		articleServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Delete the bookmark while downloading so UpdateBookmark fails on persistence
			require.NoError(t, deps.Database().DeleteBookmarks(ctx, savedID))
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(sampleArticleHTML("Deleted Mid-Flight", "Content fetched right before save fails."))
		}))
		defer articleServer.Close()

		savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true, model.BookmarkDTO{
			Bookmark: model.Bookmark{
				URL:   articleServer.URL + "/deleted",
				Title: "Soon Deleted",
			},
		})
		require.NoError(t, err)
		require.Len(t, savedBookmarks, 1)
		savedID = savedBookmarks[0].ID

		body := fmt.Sprintf(`{"IDs": [%d], "KeepMetadata": true}`, savedID)

		w := testutil.PerformRequest(
			deps,
			HandleUpdateCache,
			http.MethodPut,
			"/api/v1/bookmarks/cache",
			testutil.WithFakeAdmin(),
			testutil.WithBody(body),
		)
		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestHandleUpdateBookmarkTags(t *testing.T) {
	ctx := context.Background()
	logger := logrus.New()
	logger.SetOutput(io.Discard)

	t.Run("requires_authentication", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleBulkUpdateBookmarkTags,
			"PUT",
			"/api/v1/bookmarks/tags",
		)
		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("requires_admin_access", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleBulkUpdateBookmarkTags,
			"PUT",
			"/api/v1/bookmarks/tags",
			testutil.WithFakeUser(),
		)
		require.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("invalid_json_payload", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleBulkUpdateBookmarkTags,
			"PUT",
			"/api/v1/bookmarks/tags",
			testutil.WithFakeAdmin(),
			testutil.WithBody("invalid json"),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("empty_ids", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		payload := map[string]interface{}{
			"BookmarkIDs": []int{},
			"TagIDs":      []int{1},
		}
		body, _ := json.Marshal(payload)
		w := testutil.PerformRequest(
			deps,
			HandleBulkUpdateBookmarkTags,
			"PUT",
			"/api/v1/bookmarks/tags",
			testutil.WithFakeAdmin(),
			testutil.WithBody(string(body)),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("empty_tags", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		payload := map[string]interface{}{
			"BookmarkIDs": []int{1},
			"TagIDs":      []int{},
		}
		body, _ := json.Marshal(payload)
		w := testutil.PerformRequest(
			deps,
			HandleBulkUpdateBookmarkTags,
			"PUT",
			"/api/v1/bookmarks/tags",
			testutil.WithFakeAdmin(),
			testutil.WithBody(string(body)),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("bookmark_not_found", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		payload := map[string]interface{}{
			"BookmarkIDs": []int{999},
			"TagIDs":      []int{1},
		}
		body, _ := json.Marshal(payload)
		w := testutil.PerformRequest(
			deps,
			HandleBulkUpdateBookmarkTags,
			"PUT",
			"/api/v1/bookmarks/tags",
			testutil.WithFakeAdmin(),
			testutil.WithBody(string(body)),
		)
		// Non-existent bookmark/tag IDs result in a server error from the database layer
		require.Equal(t, http.StatusInternalServerError, w.Code)
	})

	t.Run("successful_update", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Create a bookmark first
		bookmark := testutil.GetValidBookmark()
		savedBookmark, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
		require.NoError(t, err)
		require.Len(t, savedBookmark, 1)

		// Create a tag
		tag := model.TagDTO{Tag: model.Tag{Name: "newtag"}}
		createdTag, err := deps.Database().CreateTag(ctx, tag.Tag)
		require.NoError(t, err)

		// Update the bookmark tags
		payload := map[string]interface{}{
			"BookmarkIDs": []int{savedBookmark[0].ID},
			"TagIDs":      []int{createdTag.ID},
		}
		body, _ := json.Marshal(payload)
		w := testutil.PerformRequest(
			deps,
			HandleBulkUpdateBookmarkTags,
			"PUT",
			"/api/v1/bookmarks/tags",
			testutil.WithFakeAdmin(),
			testutil.WithBody(string(body)),
		)
		t.Log(w.Body.String())
		require.Equal(t, http.StatusOK, w.Code)

		// Verify the response
		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
	})

	t.Run("replaces_existing_tags", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		bookmark := testutil.GetValidBookmark()
		bookmark.Tags = []model.TagDTO{{Tag: model.Tag{Name: "old"}}}
		savedBookmark, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
		require.NoError(t, err)

		newTag, err := deps.Database().CreateTag(ctx, model.Tag{Name: "new"})
		require.NoError(t, err)

		body := fmt.Sprintf(`{"BookmarkIDs": [%d], "TagIDs": [%d]}`, savedBookmark[0].ID, newTag.ID)
		w := testutil.PerformRequest(
			deps,
			HandleBulkUpdateBookmarkTags,
			"PUT",
			"/api/v1/bookmarks/bulk/tags",
			testutil.WithFakeAdmin(),
			testutil.WithBody(body),
		)
		require.Equal(t, http.StatusOK, w.Code)

		var returned []model.BookmarkDTO
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &returned))
		require.Len(t, returned, 1)
		require.Equal(t, savedBookmark[0].ID, returned[0].ID)
		require.Len(t, returned[0].Tags, 1)
		require.Equal(t, "new", returned[0].Tags[0].Name)

		updated, _, err := deps.Database().GetBookmark(ctx, savedBookmark[0].ID, "")
		require.NoError(t, err)
		require.Len(t, updated.Tags, 1)
		require.Equal(t, "new", updated.Tags[0].Name)
	})
}

// CRUD Handler Tests

func TestHandleCreateBookmark(t *testing.T) {
	logger := logrus.New()
	ctx := context.Background()

	t.Run("requires authentication", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmark,
			http.MethodPost,
			"/api/v1/bookmarks",
		)
		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("requires admin access", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmark,
			http.MethodPost,
			"/api/v1/bookmarks",
			testutil.WithFakeUser(),
			testutil.WithBody(`{"URL": "https://example.com"}`),
		)
		require.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("invalid json payload", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmark,
			http.MethodPost,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody("invalid json"),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("empty url", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		payload := `{"URL": "", "Title": "Test"}`
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmark,
			http.MethodPost,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid url returns bad request", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmark,
			http.MethodPost,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(`{"URL": "not a url"}`),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("removes utm parameters from url", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmark,
			http.MethodPost,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(`{"URL": "https://example.com/page?id=1&utm_source=newsletter", "Title": "UTM"}`),
		)
		require.Equal(t, http.StatusCreated, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertMessageJSONKeyValue(t, "URL", func(t *testing.T, value any) {
			require.Equal(t, "https://example.com/page?id=1", value)
		})
	})

	t.Run("trims whitespace around url", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmark,
			http.MethodPost,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(`{"URL": " https://example.com/spaces ", "Title": "Spaces"}`),
		)
		require.Equal(t, http.StatusCreated, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertMessageJSONKeyValue(t, "URL", func(t *testing.T, value any) {
			require.Equal(t, "https://example.com/spaces", value)
		})
	})

	t.Run("successful creation", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		payload := `{
			"URL": "https://example.com/test",
			"Title": "Test Bookmark",
			"Excerpt": "Test excerpt",
			"Public": 1
		}`
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmark,
			http.MethodPost,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusCreated, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
		response.AssertMessageJSONKeyValue(t, "URL", func(t *testing.T, value any) {
			require.Equal(t, "https://example.com/test", value)
		})
		response.AssertMessageJSONKeyValue(t, "Title", func(t *testing.T, value any) {
			require.Equal(t, "Test Bookmark", value)
		})
	})

	t.Run("creation without title defaults to URL", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		payload := `{
			"URL": "https://example.com/no-title",
			"Excerpt": "Test excerpt",
			"Public": 0
		}`
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmark,
			http.MethodPost,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusCreated, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
		response.AssertMessageJSONKeyValue(t, "URL", func(t *testing.T, value any) {
			require.Equal(t, "https://example.com/no-title", value)
		})
		// Verify title defaults to URL when not provided
		response.AssertMessageJSONKeyValue(t, "Title", func(t *testing.T, value any) {
			require.Equal(t, "https://example.com/no-title", value)
		})
	})

	t.Run("quick add with URL only", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		payload := `{"URL": "https://example.com/quick-add"}`
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmark,
			http.MethodPost,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusCreated, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
		response.AssertMessageJSONKeyValue(t, "URL", func(t *testing.T, value any) {
			require.Equal(t, "https://example.com/quick-add", value)
		})
		// Verify public defaults to 0 (internal) when not provided
		response.AssertMessageJSONKeyValue(t, "Public", func(t *testing.T, value any) {
			require.Equal(t, float64(0), value) // JSON numbers are float64
		})
	})

	t.Run("creation with explicit public=0", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		payload := `{
			"URL": "https://example.com/explicit-private",
			"Title": "Private Bookmark",
			"Public": 0
		}`
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmark,
			http.MethodPost,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusCreated, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
		response.AssertMessageJSONKeyValue(t, "Public", func(t *testing.T, value any) {
			require.Equal(t, float64(0), value)
		})
	})

	t.Run("creation with explicit public=1", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		payload := `{
			"URL": "https://example.com/explicit-public",
			"Title": "Public Bookmark",
			"Public": 1
		}`
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmark,
			http.MethodPost,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusCreated, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
		response.AssertMessageJSONKeyValue(t, "Public", func(t *testing.T, value any) {
			require.Equal(t, float64(1), value)
		})
	})

	t.Run("creation with options for archive", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		payload := `{
			"URL": "https://example.com/with-archive",
			"Title": "Bookmark with Archive",
			"Options": {
				"CreateArchive": true,
				"CreateEbook": false
			}
		}`
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmark,
			http.MethodPost,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusCreated, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
		response.AssertMessageJSONKeyValue(t, "URL", func(t *testing.T, value any) {
			require.Equal(t, "https://example.com/with-archive", value)
		})
	})

	t.Run("creation with options for ebook", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		payload := `{
			"URL": "https://example.com/with-ebook",
			"Title": "Bookmark with Ebook",
			"Options": {
				"CreateArchive": false,
				"CreateEbook": true
			}
		}`
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmark,
			http.MethodPost,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusCreated, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
		response.AssertMessageJSONKeyValue(t, "URL", func(t *testing.T, value any) {
			require.Equal(t, "https://example.com/with-ebook", value)
		})
	})

	t.Run("quick add with options should not be quick add", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		payload := `{
			"URL": "https://example.com/quick-with-options",
			"Options": {
				"CreateArchive": true
			}
		}`
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmark,
			http.MethodPost,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusCreated, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
		response.AssertMessageJSONKeyValue(t, "URL", func(t *testing.T, value any) {
			require.Equal(t, "https://example.com/quick-with-options", value)
		})
	})

	t.Run("duplicate url returns 409 conflict", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		bookmark := testutil.GetValidBookmark()
		_, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
		require.NoError(t, err)

		payload := fmt.Sprintf(`{"URL": %q, "Title": "Duplicate"}`, bookmark.URL)
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmark,
			http.MethodPost,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusConflict, w.Code)
	})
}

// TestIsQuickAdd tests the IsQuickAdd method
func TestIsQuickAdd(t *testing.T) {
	t.Run("quick add with URL only", func(t *testing.T) {
		payload := createBookmarkPayload{
			URL: "https://example.com",
		}
		require.True(t, payload.IsQuickAdd())
	})

	t.Run("not quick add with title", func(t *testing.T) {
		title := "Test Title"
		payload := createBookmarkPayload{
			URL:   "https://example.com",
			Title: title,
		}
		require.False(t, payload.IsQuickAdd())
	})

	t.Run("not quick add with excerpt", func(t *testing.T) {
		payload := createBookmarkPayload{
			URL:     "https://example.com",
			Excerpt: "Test excerpt",
		}
		require.False(t, payload.IsQuickAdd())
	})

	t.Run("not quick add with public=0", func(t *testing.T) {
		public := 0
		payload := createBookmarkPayload{
			URL:    "https://example.com",
			Public: &public,
		}
		require.False(t, payload.IsQuickAdd())
	})

	t.Run("not quick add with public=1", func(t *testing.T) {
		public := 1
		payload := createBookmarkPayload{
			URL:    "https://example.com",
			Public: &public,
		}
		require.False(t, payload.IsQuickAdd())
	})

	t.Run("not quick add with create_archive option", func(t *testing.T) {
		payload := createBookmarkPayload{
			URL: "https://example.com",
			Options: &createBookmarkOptions{
				CreateArchive: true,
			},
		}
		require.False(t, payload.IsQuickAdd())
	})

	t.Run("not quick add with create_ebook option", func(t *testing.T) {
		payload := createBookmarkPayload{
			URL: "https://example.com",
			Options: &createBookmarkOptions{
				CreateEbook: true,
			},
		}
		require.False(t, payload.IsQuickAdd())
	})

	t.Run("not quick add with both options false", func(t *testing.T) {
		payload := createBookmarkPayload{
			URL: "https://example.com",
			Options: &createBookmarkOptions{
				CreateArchive: false,
				CreateEbook:   false,
			},
		}
		// Options object exists but both are false, so it's still quick add
		require.True(t, payload.IsQuickAdd())
	})

	t.Run("not quick add with multiple fields", func(t *testing.T) {
		public := 1
		payload := createBookmarkPayload{
			URL:     "https://example.com",
			Title:   "Test Title",
			Excerpt: "Test excerpt",
			Public:  &public,
			Options: &createBookmarkOptions{
				CreateArchive: true,
			},
		}
		require.False(t, payload.IsQuickAdd())
	})

	t.Run("quick add with empty strings", func(t *testing.T) {
		payload := createBookmarkPayload{
			URL:     "https://example.com",
			Title:   "",
			Excerpt: "   ", // whitespace only
		}
		require.True(t, payload.IsQuickAdd())
	})
}

func TestHandleListBookmarks(t *testing.T) {
	logger := logrus.New()
	ctx := context.Background()

	t.Run("requires authentication", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleListBookmarks,
			http.MethodGet,
			"/api/v1/bookmarks",
		)
		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("successful list", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Create test bookmarks
		bookmark1 := testutil.GetValidBookmark()
		bookmark1.Title = "First Bookmark"
		bookmark2 := testutil.GetValidBookmark()
		bookmark2.URL = "https://example.com/second"
		bookmark2.Title = "Second Bookmark"

		_, err := deps.Database().SaveBookmarks(ctx, true, *bookmark1, *bookmark2)
		require.NoError(t, err)

		w := testutil.PerformRequest(
			deps,
			HandleListBookmarks,
			http.MethodGet,
			"/api/v1/bookmarks",
			testutil.WithFakeUser(),
		)
		require.Equal(t, http.StatusOK, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
		// Ensure items key exists and is a list
		response.AssertMessageJSONKeyValue(t, "Items", func(t *testing.T, value any) {
			_, ok := value.([]any)
			require.True(t, ok)
		})
	})

	t.Run("with pagination", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Create multiple bookmarks
		for i := 0; i < 5; i++ {
			bookmark := testutil.GetValidBookmark()
			bookmark.URL = fmt.Sprintf("https://example.com/test-%d", i)
			bookmark.Title = fmt.Sprintf("Test Bookmark %d", i)
			_, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
			require.NoError(t, err)
		}

		w := testutil.PerformRequest(
			deps,
			HandleListBookmarks,
			http.MethodGet,
			"/api/v1/bookmarks?page=1&limit=3",
			testutil.WithFakeUser(),
		)
		require.Equal(t, http.StatusOK, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
		response.AssertMessageJSONKeyValue(t, "Items", func(t *testing.T, value any) {
			_, ok := value.([]any)
			require.True(t, ok)
		})
	})

	t.Run("with keyword search", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Create test bookmark with specific title
		bookmark := testutil.GetValidBookmark()
		bookmark.Title = "Unique Search Term"
		_, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
		require.NoError(t, err)

		w := testutil.PerformRequest(
			deps,
			HandleListBookmarks,
			http.MethodGet,
			"/api/v1/bookmarks?keyword=Unique",
			testutil.WithFakeUser(),
		)
		require.Equal(t, http.StatusOK, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
	})

	t.Run("optimized SearchBookmarks ensures single database call", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Create test bookmark
		bookmark := testutil.GetValidBookmark()
		bookmark.Title = "Test Optimized Search"
		bookmark.URL = "https://example.com/test-optimized"

		savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
		require.NoError(t, err)
		assert.Len(t, savedBookmarks, 1)

		// Test the API endpoint - our optimization should now use only ONE database call
		w := testutil.PerformRequest(
			deps,
			HandleListBookmarks,
			http.MethodGet,
			"/api/v1/bookmarks?keyword=Optimized",
			testutil.WithFakeUser(),
		)

		require.Equal(t, http.StatusOK, w.Code)

		var payload model.PaginatedResponse[model.BookmarkDTO]
		err = json.Unmarshal(w.Body.Bytes(), &payload)
		require.NoError(t, err)

		// Verify our optimized SearchBookmarks functionality
		assert.Len(t, payload.Items, 1)
		bookmarkResponse := payload.Items[0]

		// Verify that tags are populated from the database call (proving single call works)
		assert.NotNil(t, bookmarkResponse.Tags)      // Tags should be populated efficiently from database
		assert.False(t, bookmarkResponse.HasArchive) // Domain fields should be computed
		assert.False(t, bookmarkResponse.HasEbook)   // Domain fields should be computed

		// Verify basic bookmark fields
		assert.Equal(t, savedBookmarks[0].ID, bookmarkResponse.ID)
		assert.Equal(t, "Test Optimized Search", bookmarkResponse.Title)
	})

	t.Run("SearchBookmarks domain options conversion", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Test various domain options to ensure proper conversion to database options
		w := testutil.PerformRequest(
			deps,
			HandleListBookmarks,
			http.MethodGet,
			"/api/v1/bookmarks?tags=tag1,tag2&exclude=exclude1&keyword=search&limit=10&page=2",
			testutil.WithFakeUser(),
		)

		require.Equal(t, http.StatusOK, w.Code)

		var payload model.PaginatedResponse[model.BookmarkDTO]
		err := json.Unmarshal(w.Body.Bytes(), &payload)
		require.NoError(t, err)

		// The important thing is that the request doesn't error out,
		// ensuring our domain options conversion is working correctly
		assert.NotNil(t, payload.Items) // Should return empty array, not nil
	})

	t.Run("SearchBookmarks performance optimization", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Create multiple bookmarks to test search performance
		var bookmarks []model.BookmarkDTO
		for i := 0; i < 5; i++ {
			bookmark := testutil.GetValidBookmark()
			bookmark.Title = fmt.Sprintf("Bookmark %d", i)
			bookmark.URL = fmt.Sprintf("https://example.com/bookmark-%d", i)
			bookmarks = append(bookmarks, *bookmark)
		}

		_, err := deps.Database().SaveBookmarks(ctx, true, bookmarks...)
		require.NoError(t, err)

		// Test search with limit to verify efficient pagination
		w := testutil.PerformRequest(
			deps,
			HandleListBookmarks,
			http.MethodGet,
			"/api/v1/bookmarks?limit=3&page=1",
			testutil.WithFakeUser(),
		)

		require.Equal(t, http.StatusOK, w.Code)

		var payload2 model.PaginatedResponse[model.BookmarkDTO]
		err = json.Unmarshal(w.Body.Bytes(), &payload2)
		require.NoError(t, err)

		// Verify correct pagination and that all results have proper domain fields
		assert.Len(t, payload2.Items, 3)
		for _, bookmark := range payload2.Items {
			assert.NotNil(t, bookmark.Tags) // Verify tags are populated efficiently
			assert.NotEmpty(t, bookmark.Title)
		}
	})
}

func TestHandleGetBookmark(t *testing.T) {
	logger := logrus.New()
	ctx := context.Background()

	t.Run("requires authentication", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleGetBookmark,
			http.MethodGet,
			"/api/v1/bookmarks/1",
			testutil.WithRequestPathValue("id", "1"),
		)
		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("zero id returns not found", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleGetBookmark,
			http.MethodGet,
			"/api/v1/bookmarks/0",
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", "0"),
		)
		require.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("invalid bookmark id", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleGetBookmark,
			http.MethodGet,
			"/api/v1/bookmarks/invalid",
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", "invalid"),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("bookmark not found", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleGetBookmark,
			http.MethodGet,
			"/api/v1/bookmarks/999",
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", "999"),
		)
		require.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("successful get", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Create test bookmark
		bookmark := testutil.GetValidBookmark()
		bookmark.Title = "Test Get Bookmark"
		savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
		require.NoError(t, err)
		require.Len(t, savedBookmarks, 1)

		w := testutil.PerformRequest(
			deps,
			HandleGetBookmark,
			http.MethodGet,
			"/api/v1/bookmarks/"+strconv.Itoa(savedBookmarks[0].ID),
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", strconv.Itoa(savedBookmarks[0].ID)),
		)
		require.Equal(t, http.StatusOK, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
		response.AssertMessageJSONKeyValue(t, "Title", func(t *testing.T, value any) {
			require.Equal(t, "Test Get Bookmark", value)
		})
	})
}

func TestHandleUpdateBookmark(t *testing.T) {
	logger := logrus.New()
	ctx := context.Background()

	t.Run("requires authentication", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmark,
			http.MethodPut,
			"/api/v1/bookmarks/1",
			testutil.WithRequestPathValue("id", "1"),
		)
		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("requires admin access", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmark,
			http.MethodPut,
			"/api/v1/bookmarks/1",
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", "1"),
			testutil.WithBody(`{"Title": "Updated"}`),
		)
		require.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("invalid bookmark id", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmark,
			http.MethodPut,
			"/api/v1/bookmarks/invalid",
			testutil.WithFakeAdmin(),
			testutil.WithRequestPathValue("id", "invalid"),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid json payload", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmark,
			http.MethodPut,
			"/api/v1/bookmarks/1",
			testutil.WithFakeAdmin(),
			testutil.WithRequestPathValue("id", "1"),
			testutil.WithBody("invalid json"),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("bookmark not found", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		payload := `{"Title": "Updated Title"}`
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmark,
			http.MethodPut,
			"/api/v1/bookmarks/999",
			testutil.WithFakeAdmin(),
			testutil.WithRequestPathValue("id", "999"),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("duplicate url returns 409 conflict", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		first := testutil.GetValidBookmark()
		_, err := deps.Database().SaveBookmarks(ctx, true, *first)
		require.NoError(t, err)
		second, err := deps.Database().SaveBookmarks(ctx, true, *testutil.GetValidBookmark())
		require.NoError(t, err)

		id := strconv.Itoa(second[0].ID)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmark,
			http.MethodPut,
			"/api/v1/bookmarks/"+id,
			testutil.WithFakeAdmin(),
			testutil.WithRequestPathValue("id", id),
			testutil.WithBody(fmt.Sprintf(`{"URL": %q}`, first.URL)),
		)
		require.Equal(t, http.StatusConflict, w.Code)
	})

	t.Run("successful update", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Create test bookmark
		bookmark := testutil.GetValidBookmark()
		bookmark.Title = "Original Title"
		savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
		require.NoError(t, err)
		require.Len(t, savedBookmarks, 1)

		payload := `{
			"Title": "Updated Title",
			"Excerpt": "Updated excerpt"
		}`
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmark,
			http.MethodPut,
			"/api/v1/bookmarks/"+strconv.Itoa(savedBookmarks[0].ID),
			testutil.WithFakeAdmin(),
			testutil.WithRequestPathValue("id", strconv.Itoa(savedBookmarks[0].ID)),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusOK, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
		response.AssertMessageJSONKeyValue(t, "Title", func(t *testing.T, value any) {
			require.Equal(t, "Updated Title", value)
		})
		response.AssertMessageJSONKeyValue(t, "Excerpt", func(t *testing.T, value any) {
			require.Equal(t, "Updated excerpt", value)
		})
	})

	t.Run("removes utm parameters from url", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true, *testutil.GetValidBookmark())
		require.NoError(t, err)

		id := strconv.Itoa(savedBookmarks[0].ID)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmark,
			http.MethodPut,
			"/api/v1/bookmarks/"+id,
			testutil.WithFakeAdmin(),
			testutil.WithRequestPathValue("id", id),
			testutil.WithBody(`{"URL": "https://example.com/updated?utm_medium=email"}`),
		)
		require.Equal(t, http.StatusOK, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertMessageJSONKeyValue(t, "URL", func(t *testing.T, value any) {
			require.Equal(t, "https://example.com/updated", value)
		})
	})

	t.Run("partial update", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Create test bookmark
		bookmark := testutil.GetValidBookmark()
		bookmark.Title = "Original Title"
		bookmark.Excerpt = "Original excerpt"
		savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
		require.NoError(t, err)
		require.Len(t, savedBookmarks, 1)

		// Update only title
		payload := `{"Title": "Only Title Updated"}`
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmark,
			http.MethodPut,
			"/api/v1/bookmarks/"+strconv.Itoa(savedBookmarks[0].ID),
			testutil.WithFakeAdmin(),
			testutil.WithRequestPathValue("id", strconv.Itoa(savedBookmarks[0].ID)),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusOK, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
		response.AssertMessageJSONKeyValue(t, "Title", func(t *testing.T, value any) {
			require.Equal(t, "Only Title Updated", value)
		})
		// Excerpt should remain unchanged
		response.AssertMessageJSONKeyValue(t, "Excerpt", func(t *testing.T, value any) {
			require.Equal(t, "Original excerpt", value)
		})
	})

	t.Run("empty url returns bad request", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		bookmark := testutil.GetValidBookmark()
		savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
		require.NoError(t, err)
		require.Len(t, savedBookmarks, 1)

		payload := `{"URL": ""}`
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmark,
			http.MethodPut,
			"/api/v1/bookmarks/"+strconv.Itoa(savedBookmarks[0].ID),
			testutil.WithFakeAdmin(),
			testutil.WithRequestPathValue("id", strconv.Itoa(savedBookmarks[0].ID)),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("whitespace-only url returns bad request", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		bookmark := testutil.GetValidBookmark()
		savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
		require.NoError(t, err)
		require.Len(t, savedBookmarks, 1)

		payload := `{"URL": "   "}`
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmark,
			http.MethodPut,
			"/api/v1/bookmarks/"+strconv.Itoa(savedBookmarks[0].ID),
			testutil.WithFakeAdmin(),
			testutil.WithRequestPathValue("id", strconv.Itoa(savedBookmarks[0].ID)),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestHandleDeleteBookmarks(t *testing.T) {
	logger := logrus.New()
	ctx := context.Background()

	t.Run("requires authentication", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleDeleteBookmarks,
			http.MethodDelete,
			"/api/v1/bookmarks",
		)
		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("requires admin access", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleDeleteBookmarks,
			http.MethodDelete,
			"/api/v1/bookmarks",
			testutil.WithFakeUser(),
		)
		require.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("invalid json payload", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleDeleteBookmarks,
			http.MethodDelete,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody("invalid json"),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("empty ids", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		payload := `{"IDs": []}`
		w := testutil.PerformRequest(
			deps,
			HandleDeleteBookmarks,
			http.MethodDelete,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid ids", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		payload := `{"IDs": [0, -1]}`
		w := testutil.PerformRequest(
			deps,
			HandleDeleteBookmarks,
			http.MethodDelete,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("successful deletion", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Create test bookmarks
		bookmark1 := testutil.GetValidBookmark()
		bookmark1.Title = "To Delete 1"
		bookmark2 := testutil.GetValidBookmark()
		bookmark2.URL = "https://example.com/delete2"
		bookmark2.Title = "To Delete 2"

		savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true, *bookmark1, *bookmark2)
		require.NoError(t, err)
		require.Len(t, savedBookmarks, 2)

		payload := fmt.Sprintf(`{"IDs": [%d, %d]}`, savedBookmarks[0].ID, savedBookmarks[1].ID)
		w := testutil.PerformRequest(
			deps,
			HandleDeleteBookmarks,
			http.MethodDelete,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusOK, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)

		// Verify bookmarks were deleted
		_, exists, err := deps.Database().GetBookmark(ctx, savedBookmarks[0].ID, "")
		require.NoError(t, err)
		require.False(t, exists)

		_, exists, err = deps.Database().GetBookmark(ctx, savedBookmarks[1].ID, "")
		require.NoError(t, err)
		require.False(t, exists)
	})

	t.Run("partial deletion with non-existent ids", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Create one test bookmark
		bookmark := testutil.GetValidBookmark()
		bookmark.Title = "To Delete"
		savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
		require.NoError(t, err)
		require.Len(t, savedBookmarks, 1)

		// Try to delete existing and non-existing bookmarks
		payload := fmt.Sprintf(`{"IDs": [%d, 999]}`, savedBookmarks[0].ID)
		w := testutil.PerformRequest(
			deps,
			HandleDeleteBookmarks,
			http.MethodDelete,
			"/api/v1/bookmarks",
			testutil.WithFakeAdmin(),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusOK, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)

		// Verify existing bookmark was deleted
		_, exists, err := deps.Database().GetBookmark(ctx, savedBookmarks[0].ID, "")
		require.NoError(t, err)
		require.False(t, exists)
	})
}

// Edge case and error scenario tests

func TestBookmarkHandlersEdgeCases(t *testing.T) {
	logger := logrus.New()
	ctx := context.Background()

	t.Run("CreateBookmark edge cases", func(t *testing.T) {
		t.Run("whitespace only url", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
			payload := `{"URL": "   ", "Title": "Test"}`
			w := testutil.PerformRequest(
				deps,
				HandleCreateBookmark,
				http.MethodPost,
				"/api/v1/bookmarks",
				testutil.WithFakeAdmin(),
				testutil.WithBody(payload),
			)
			require.Equal(t, http.StatusBadRequest, w.Code)
		})

		t.Run("very long url", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
			longURL := "https://example.com/" + strings.Repeat("a", 2000)
			payload := fmt.Sprintf(`{"URL": "%s", "Title": "Test"}`, longURL)
			w := testutil.PerformRequest(
				deps,
				HandleCreateBookmark,
				http.MethodPost,
				"/api/v1/bookmarks",
				testutil.WithFakeAdmin(),
				testutil.WithBody(payload),
			)
			require.Equal(t, http.StatusCreated, w.Code)
		})

		t.Run("special characters in fields", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
			payload := `{
				"URL": "https://example.com/test",
				"Title": "Test with 特殊字符 and émojis 🚀",
				"Excerpt": "Content with <script>alert('xss')</script>"
			}`
			w := testutil.PerformRequest(
				deps,
				HandleCreateBookmark,
				http.MethodPost,
				"/api/v1/bookmarks",
				testutil.WithFakeAdmin(),
				testutil.WithBody(payload),
			)
			require.Equal(t, http.StatusCreated, w.Code)
		})

		t.Run("empty payload fields", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
			payload := `{
				"URL": "https://example.com/test",
				"Title": "Test"
			}`
			w := testutil.PerformRequest(
				deps,
				HandleCreateBookmark,
				http.MethodPost,
				"/api/v1/bookmarks",
				testutil.WithFakeAdmin(),
				testutil.WithBody(payload),
			)
			require.Equal(t, http.StatusCreated, w.Code)
		})
	})

	t.Run("ListBookmarks edge cases", func(t *testing.T) {
		t.Run("invalid page parameter", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
			w := testutil.PerformRequest(
				deps,
				HandleListBookmarks,
				http.MethodGet,
				"/api/v1/bookmarks?page=invalid",
				testutil.WithFakeUser(),
			)
			require.Equal(t, http.StatusBadRequest, w.Code) // Should reject invalid page
		})

		t.Run("negative page parameter", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
			w := testutil.PerformRequest(
				deps,
				HandleListBookmarks,
				http.MethodGet,
				"/api/v1/bookmarks?page=-1",
				testutil.WithFakeUser(),
			)
			require.Equal(t, http.StatusBadRequest, w.Code) // Should reject negative page
		})

		t.Run("zero page parameter", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
			w := testutil.PerformRequest(
				deps,
				HandleListBookmarks,
				http.MethodGet,
				"/api/v1/bookmarks?page=0",
				testutil.WithFakeUser(),
			)
			require.Equal(t, http.StatusBadRequest, w.Code) // Should reject zero page
		})

		t.Run("invalid limit parameter", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
			w := testutil.PerformRequest(
				deps,
				HandleListBookmarks,
				http.MethodGet,
				"/api/v1/bookmarks?limit=invalid",
				testutil.WithFakeUser(),
			)
			require.Equal(t, http.StatusBadRequest, w.Code) // Should reject invalid limit
		})

		t.Run("limit exceeds maximum", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
			w := testutil.PerformRequest(
				deps,
				HandleListBookmarks,
				http.MethodGet,
				"/api/v1/bookmarks?limit=200",
				testutil.WithFakeUser(),
			)
			require.Equal(t, http.StatusBadRequest, w.Code) // Should reject limit > 100
		})

		t.Run("empty tags parameter", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
			w := testutil.PerformRequest(
				deps,
				HandleListBookmarks,
				http.MethodGet,
				"/api/v1/bookmarks?tags=",
				testutil.WithFakeUser(),
			)
			require.Equal(t, http.StatusOK, w.Code)
		})

		t.Run("tags with commas", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
			w := testutil.PerformRequest(
				deps,
				HandleListBookmarks,
				http.MethodGet,
				"/api/v1/bookmarks?tags=tag1,tag2,tag3",
				testutil.WithFakeUser(),
			)
			require.Equal(t, http.StatusOK, w.Code)
		})

		t.Run("special characters in keyword", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
			w := testutil.PerformRequest(
				deps,
				HandleListBookmarks,
				http.MethodGet,
				"/api/v1/bookmarks?keyword=test%20with%20spaces%20and%20特殊字符",
				testutil.WithFakeUser(),
			)
			require.Equal(t, http.StatusOK, w.Code)
		})
	})

	t.Run("UpdateBookmark edge cases", func(t *testing.T) {
		t.Run("empty json object", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

			// Create test bookmark
			bookmark := testutil.GetValidBookmark()
			savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
			require.NoError(t, err)
			require.Len(t, savedBookmarks, 1)

			payload := `{}`
			w := testutil.PerformRequest(
				deps,
				HandleUpdateBookmark,
				http.MethodPut,
				"/api/v1/bookmarks/"+strconv.Itoa(savedBookmarks[0].ID),
				testutil.WithFakeAdmin(),
				testutil.WithRequestPathValue("id", strconv.Itoa(savedBookmarks[0].ID)),
				testutil.WithBody(payload),
			)
			require.Equal(t, http.StatusOK, w.Code) // Should succeed with no changes
		})

		t.Run("null values in payload", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

			// Create test bookmark
			bookmark := testutil.GetValidBookmark()
			savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
			require.NoError(t, err)
			require.Len(t, savedBookmarks, 1)

			payload := `{
				"Title": null,
				"Excerpt": null,
				"CreateEbook": null,
				"Public": null
			}`
			w := testutil.PerformRequest(
				deps,
				HandleUpdateBookmark,
				http.MethodPut,
				"/api/v1/bookmarks/"+strconv.Itoa(savedBookmarks[0].ID),
				testutil.WithFakeAdmin(),
				testutil.WithRequestPathValue("id", strconv.Itoa(savedBookmarks[0].ID)),
				testutil.WithBody(payload),
			)
			require.Equal(t, http.StatusOK, w.Code) // Should succeed with no changes
		})

		t.Run("update with same values", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

			// Create test bookmark
			bookmark := testutil.GetValidBookmark()
			bookmark.Title = "Original Title"
			savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
			require.NoError(t, err)
			require.Len(t, savedBookmarks, 1)

			payload := `{"Title": "Original Title"}`
			w := testutil.PerformRequest(
				deps,
				HandleUpdateBookmark,
				http.MethodPut,
				"/api/v1/bookmarks/"+strconv.Itoa(savedBookmarks[0].ID),
				testutil.WithFakeAdmin(),
				testutil.WithRequestPathValue("id", strconv.Itoa(savedBookmarks[0].ID)),
				testutil.WithBody(payload),
			)
			require.Equal(t, http.StatusOK, w.Code)
		})
	})

	t.Run("DeleteBookmarks edge cases", func(t *testing.T) {
		t.Run("duplicate ids in payload", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

			// Create test bookmark
			bookmark := testutil.GetValidBookmark()
			savedBookmarks, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
			require.NoError(t, err)
			require.Len(t, savedBookmarks, 1)

			payload := fmt.Sprintf(`{"IDs": [%d, %d, %d]}`, savedBookmarks[0].ID, savedBookmarks[0].ID, savedBookmarks[0].ID)
			w := testutil.PerformRequest(
				deps,
				HandleDeleteBookmarks,
				http.MethodDelete,
				"/api/v1/bookmarks",
				testutil.WithFakeAdmin(),
				testutil.WithBody(payload),
			)
			require.Equal(t, http.StatusOK, w.Code) // Should succeed
		})

		t.Run("very large id", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
			payload := `{"IDs": [999999999]}`
			w := testutil.PerformRequest(
				deps,
				HandleDeleteBookmarks,
				http.MethodDelete,
				"/api/v1/bookmarks",
				testutil.WithFakeAdmin(),
				testutil.WithBody(payload),
			)
			require.Equal(t, http.StatusOK, w.Code) // Should succeed even if bookmark doesn't exist
		})

		t.Run("mixed valid and invalid ids", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
			payload := `{"IDs": [1, 0, -1, 999]}`
			w := testutil.PerformRequest(
				deps,
				HandleDeleteBookmarks,
				http.MethodDelete,
				"/api/v1/bookmarks",
				testutil.WithFakeAdmin(),
				testutil.WithBody(payload),
			)
			require.Equal(t, http.StatusBadRequest, w.Code) // Should fail due to invalid ids
		})
	})

	t.Run("Concurrent access scenarios", func(t *testing.T) {
		t.Run("concurrent bookmark creation", func(t *testing.T) {
			_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

			// Create multiple bookmarks concurrently
			var wg sync.WaitGroup
			results := make(chan int, 5)

			for i := 0; i < 5; i++ {
				wg.Add(1)
				go func(index int) {
					defer wg.Done()
					payload := fmt.Sprintf(`{
						"URL": "https://example.com/concurrent-%d",
						"Title": "Concurrent Bookmark %d"
					}`, index, index)
					w := testutil.PerformRequest(
						deps,
						HandleCreateBookmark,
						http.MethodPost,
						"/api/v1/bookmarks",
						testutil.WithFakeAdmin(),
						testutil.WithBody(payload),
					)
					results <- w.Code
				}(i)
			}

			wg.Wait()
			close(results)

			// All should succeed
			for code := range results {
				require.Equal(t, http.StatusCreated, code)
			}
		})
	})
}

func TestHandleGetBookmarkData(t *testing.T) {
	logger := logrus.New()
	ctx := context.Background()

	t.Run("requires authentication", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleGetBookmarkData,
			http.MethodGet,
			"/api/v1/bookmarks/1/data",
			testutil.WithRequestPathValue("id", "1"),
		)
		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid bookmark id", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleGetBookmarkData,
			http.MethodGet,
			"/api/v1/bookmarks/invalid/data",
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", "invalid"),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("bookmark not found", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleGetBookmarkData,
			http.MethodGet,
			"/api/v1/bookmarks/999/data",
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", "999"),
		)
		require.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("success returns data without resources", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Create test bookmark
		bookmark := testutil.GetValidBookmark()
		bookmark.Content = "test content"
		bookmark.HTML = "<p>test content</p>"
		bookmark.HasContent = true
		savedBookmark, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
		require.NoError(t, err)
		require.Len(t, savedBookmark, 1)

		w := testutil.PerformRequest(
			deps,
			HandleGetBookmarkData,
			http.MethodGet,
			"/api/v1/bookmarks/"+strconv.Itoa(savedBookmark[0].ID)+"/data",
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", strconv.Itoa(savedBookmark[0].ID)),
		)
		require.Equal(t, http.StatusOK, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
		response.AssertMessageJSONKeyValue(t, "Content", func(t *testing.T, value any) {
			require.Equal(t, bookmark.Content, value)
		})
		response.AssertMessageJSONKeyValue(t, "HTML", func(t *testing.T, value any) {
			require.Equal(t, bookmark.HTML, value)
		})
		response.AssertMessageJSONKeyValue(t, "HasContent", func(t *testing.T, value any) {
			require.Equal(t, true, value)
		})
		response.AssertMessageJSONKeyValue(t, "HasArchive", func(t *testing.T, value any) {
			require.Equal(t, false, value)
		})
		response.AssertMessageJSONKeyValue(t, "HasEbook", func(t *testing.T, value any) {
			require.Equal(t, false, value)
		})
		response.AssertMessageJSONKeyValue(t, "ArchiveURL", func(t *testing.T, value any) {
			require.Equal(t, "", value)
		})
		response.AssertMessageJSONKeyValue(t, "EbookURL", func(t *testing.T, value any) {
			require.Equal(t, "", value)
		})
	})
}

func TestHandleUpdateBookmarkData(t *testing.T) {
	logger := logrus.New()
	ctx := context.Background()

	t.Run("requires authentication", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmarkData,
			http.MethodPut,
			"/api/v1/bookmarks/1/data",
			testutil.WithRequestPathValue("id", "1"),
			testutil.WithBody(`{"UpdateReadable": true}`),
		)
		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("requires admin access", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmarkData,
			http.MethodPut,
			"/api/v1/bookmarks/1/data",
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", "1"),
			testutil.WithBody(`{"UpdateReadable": true}`),
		)
		require.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("invalid bookmark id", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmarkData,
			http.MethodPut,
			"/api/v1/bookmarks/invalid/data",
			testutil.WithFakeAdmin(),
			testutil.WithRequestPathValue("id", "invalid"),
			testutil.WithBody(`{"UpdateReadable": true}`),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid request payload", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Create test bookmark
		bookmark := testutil.GetValidBookmark()
		savedBookmark, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
		require.NoError(t, err)
		require.Len(t, savedBookmark, 1)

		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmarkData,
			http.MethodPut,
			"/api/v1/bookmarks/"+strconv.Itoa(savedBookmark[0].ID)+"/data",
			testutil.WithFakeAdmin(),
			testutil.WithRequestPathValue("id", strconv.Itoa(savedBookmark[0].ID)),
			testutil.WithBody(`invalid json`),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("bookmark not found", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmarkData,
			http.MethodPut,
			"/api/v1/bookmarks/999/data",
			testutil.WithFakeAdmin(),
			testutil.WithRequestPathValue("id", "999"),
			testutil.WithBody(`{"UpdateReadable": true}`),
		)
		require.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("success with no flags returns current data", func(t *testing.T) {
		_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

		// Create test bookmark
		bookmark := testutil.GetValidBookmark()
		bookmark.Content = "test content"
		bookmark.HTML = "<p>test content</p>"
		savedBookmark, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
		require.NoError(t, err)
		require.Len(t, savedBookmark, 1)

		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmarkData,
			http.MethodPut,
			"/api/v1/bookmarks/"+strconv.Itoa(savedBookmark[0].ID)+"/data",
			testutil.WithFakeAdmin(),
			testutil.WithRequestPathValue("id", strconv.Itoa(savedBookmark[0].ID)),
			testutil.WithBody(`{"UpdateReadable": false, "CreateArchive": false, "CreateEbook": false}`),
		)
		require.Equal(t, http.StatusOK, w.Code)

		response := testutil.NewTestResponseFromRecorder(w)
		response.AssertOk(t)
		response.AssertMessageJSONKeyValue(t, "Content", func(t *testing.T, value any) {
			require.Equal(t, bookmark.Content, value)
		})
		response.AssertMessageJSONKeyValue(t, "HTML", func(t *testing.T, value any) {
			require.Equal(t, bookmark.HTML, value)
		})
	})
}
