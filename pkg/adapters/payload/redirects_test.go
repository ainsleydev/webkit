package payload

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/ainsleyclark/go-payloadcms"
	payloadfakes "github.com/ainsleyclark/go-payloadcms/fakes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ainsleydev/webkit/pkg/cache"
	"github.com/ainsleydev/webkit/pkg/webkit"
)

func TestRedirects(t *testing.T) {
	t.Parallel()

	var (
		fromURL   = "/test"
		redirects = []redirect{
			{From: fromURL, To: "/new", Code: redirectsCode301},
		}
	)

	tt := map[string]struct {
		url        string
		mock       func(cols *payloadfakes.MockCollectionService, store cache.Store)
		wantURL    string
		wantStatus int
	}{
		"Skipped": {
			url:        "/favicon.ico",
			wantStatus: 200,
		},
		"API error returns nil": {
			url: fromURL,
			mock: func(cols *payloadfakes.MockCollectionService, _ cache.Store) {
				cols.ListFunc = func(ctx context.Context, collection payloadcms.Collection, params payloadcms.ListParams, out any, opts ...payloadcms.RequestOption) (payloadcms.Response, error) {
					return payloadcms.Response{}, errors.New("error")
				}
			},
			wantStatus: http.StatusOK,
		},
		"Invalid number defaults to 301": {
			url: fromURL,
			mock: func(_ *payloadfakes.MockCollectionService, store cache.Store) {
				store.Set(context.TODO(), redirectCacheKey, []redirect{
					{From: fromURL, To: "/new", Code: "wrong"},
				}, cache.Options{})
			},
			wantStatus: http.StatusMovedPermanently,
			wantURL:    "/new",
		},
		"No Matches": {
			url: fromURL,
			mock: func(_ *payloadfakes.MockCollectionService, store cache.Store) {
				store.Set(context.TODO(), redirectCacheKey, []redirect{
					{From: "/wrong", To: "/new", Code: redirectsCode301},
				}, cache.Options{})
			},
			wantStatus: http.StatusOK,
		},
		"Redirects 301 from API": {
			url: fromURL,
			mock: func(cols *payloadfakes.MockCollectionService, _ cache.Store) {
				cols.ListFunc = func(ctx context.Context, collection payloadcms.Collection, params payloadcms.ListParams, out any, opts ...payloadcms.RequestOption) (payloadcms.Response, error) {
					*out.(*payloadcms.ListResponse[redirect]) = payloadcms.ListResponse[redirect]{
						Docs: redirects,
					}
					return payloadcms.Response{}, nil
				}
			},
			wantStatus: http.StatusMovedPermanently,
			wantURL:    "/new",
		},
		"Redirects 301 from Cache": {
			url: fromURL,
			mock: func(_ *payloadfakes.MockCollectionService, store cache.Store) {
				store.Set(context.TODO(), redirectCacheKey, redirects, cache.Options{})
			},
			wantStatus: http.StatusMovedPermanently,
			wantURL:    "/new",
		},
	}
	for name, test := range tt {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			app := webkit.New()
			req := httptest.NewRequest(http.MethodGet, test.url, nil)
			rr := httptest.NewRecorder()

			store := cache.NewInMemory(time.Hour)
			collections := payloadfakes.NewMockCollectionService()
			payload := &payloadcms.Client{
				Collections: collections,
			}

			if test.mock != nil {
				test.mock(collections, store)
			}

			app.Plug(redirectMiddleware(payload, store))
			app.Get(test.url, func(c *webkit.Context) error {
				return c.String(http.StatusOK, "Middleware")
			})
			app.ServeHTTP(rr, req)

			assert.Equal(t, test.wantStatus, rr.Code)
			assert.Equal(t, test.wantURL, rr.Header().Get("Location"))
		})
	}
}

// Payload returns 10 documents when a request has no limit, and all of them when
// the limit is 0, so the test server does the same.
func TestRedirects_MoreThanDefaultLimit(t *testing.T) {
	t.Parallel()

	const (
		defaultLimit = 10
		total        = 25
	)

	redirects := make([]redirect, total)
	for i := range redirects {
		redirects[i] = redirect{
			From: fmt.Sprintf("/old-%d", i),
			To:   fmt.Sprintf("/new-%d", i),
			Code: redirectsCode301,
		}
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
		if err != nil {
			limit = defaultLimit
		}
		docs := redirects
		if limit > 0 {
			docs = redirects[:limit]
		}
		assert.NoError(t, json.NewEncoder(w).Encode(payloadcms.ListResponse[redirect]{Docs: docs}))
	}))
	t.Cleanup(server.Close)

	client, err := payloadcms.New(payloadcms.WithBaseURL(server.URL))
	require.NoError(t, err)

	app := webkit.New()
	app.Plug(redirectMiddleware(client, cache.NewInMemory(time.Hour)))
	app.Get("/old-24", func(c *webkit.Context) error {
		return c.String(http.StatusOK, "Middleware")
	})

	rr := httptest.NewRecorder()
	app.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/old-24", nil))

	assert.Equal(t, http.StatusMovedPermanently, rr.Code)
	assert.Equal(t, "/new-24", rr.Header().Get("Location"))
}
