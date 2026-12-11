package admin_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-1974: the media picker can upload a new file.
func TestMediaPickerUpload_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for media picker upload tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "media_picker_upload_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test media_picker_upload_test.js: %v\n%s", err, out)
	}
}

func TestMediaPickerUpload_PickerWiresUpload(t *testing.T) {
	index, err := os.ReadFile("dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	uploadPos := strings.Index(string(index), `src="/admin/media_picker_upload.js"`)
	adminPos := strings.Index(string(index), `src="/admin/admin.js"`)
	if uploadPos < 0 || uploadPos > adminPos {
		t.Fatal("index.html must load media_picker_upload.js before admin.js")
	}
	js, err := os.ReadFile("dist/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	body := string(js)
	start := strings.Index(body, "function openMediaPicker(")
	if start < 0 {
		t.Fatal("admin.js must define openMediaPicker")
	}
	end := strings.Index(body[start:], "\n    function ")
	picker := body[start : start+end]
	if !strings.Contains(picker, "mountMediaPickerUpload(") {
		t.Fatal("openMediaPicker must mount the upload control")
	}
	if !strings.Contains(body, "ShopandaMediaPickerUpload.bind(") {
		t.Fatal("admin.js must bind ShopandaMediaPickerUpload")
	}
}
