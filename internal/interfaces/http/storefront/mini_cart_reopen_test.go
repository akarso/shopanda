package storefront_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func storefrontChromeBinary() string {
	if path := os.Getenv("CHROME_PATH"); path != "" {
		info, err := os.Stat(path)
		if err == nil && !info.IsDir() {
			return path
		}
	}
	for _, name := range []string{"chrome", "google-chrome", "google-chrome-stable", "chromium", "chromium-browser"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

func TestStorefrontMiniCart_ReopenRefetches(t *testing.T) {
	chrome := storefrontChromeBinary()
	if chrome == "" {
		t.Skip("chrome is required to check that intersect refetches the mini-cart on reopen")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required: %v", err)
	}

	theme := repoThemesRoot(t)
	var hits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /fragments/mini-cart", func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "<p>Cart %d</p>", n)
	})
	mux.HandleFunc("GET /count", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"n":%d}`, hits.Load())
	})
	mux.HandleFunc("GET /htmx.min.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(theme, "default", "static", "js", "htmx.min.js"))
	})
	mux.HandleFunc("GET /nav-disclosure.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(theme, "default", "static", "js", "nav-disclosure.js"))
	})
	mux.HandleFunc("GET /style.css", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(theme, "default", "static", "css", "style.css"))
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!DOCTYPE html>
<html><head><link rel="stylesheet" href="/style.css"></head>
<body>
<div class="cart-widget">
<details class="cart-widget__details">
<summary class="cart-widget__toggle">Cart preview</summary>
<div id="mini-cart" class="mini-cart-shell" hx-get="/fragments/mini-cart" hx-trigger="intersect" hx-swap="innerHTML"><p>Loading cart…</p></div>
</details>
</div>
<script src="/htmx.min.js"></script>
<script src="/nav-disclosure.js" defer></script>
</body></html>`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "mini_cart_reopen_test.js")
	cmd.Dir = "."
	cmd.Env = append(os.Environ(), "PAGE_URL="+srv.URL+"/", "CHROME_PATH="+chrome)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("mini-cart reopen: %v\n%s", err, out)
	}
}
