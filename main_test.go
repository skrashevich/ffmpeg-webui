package main

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func resetState(t *testing.T) {
	t.Helper()
	jobsLock.Lock()
	jobs = make(map[string]*Job)
	jobsLock.Unlock()
}

func withTempDirs(t *testing.T) func() {
	t.Helper()
	oldUpload := uploadDir
	oldOutput := outputDir
	uploadDir = t.TempDir()
	outputDir = t.TempDir()
	return func() {
		uploadDir = oldUpload
		outputDir = oldOutput
	}
}

func TestBuildFFmpegArgsCustom(t *testing.T) {
	args := buildFFmpegArgs("in.mp4", "out.mp4", "custom", "-i {input} -c copy {output}")
	if len(args) == 0 {
		t.Fatalf("expected args, got empty")
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "in.mp4") || !strings.Contains(joined, "out.mp4") {
		t.Fatalf("expected placeholders to be replaced, got: %v", args)
	}
}

func TestGetOutputExtCustom(t *testing.T) {
	if ext := getOutputExt("custom", "-i {input} out.flac", ""); ext != ".flac" {
		t.Fatalf("expected .flac, got %s", ext)
	}
	if ext := getOutputExt("custom", "-i {input} out.gif", ""); ext != ".gif" {
		t.Fatalf("expected .gif, got %s", ext)
	}
	if ext := getOutputExt("custom", "-i {input} -f adts {output}", ""); ext != ".adts" {
		t.Fatalf("expected .adts, got %s", ext)
	}
	if ext := getOutputExt("custom", "-i {input} out.mp3", ".adts"); ext != ".adts" {
		t.Fatalf("expected output_ext override .adts, got %s", ext)
	}
}

func TestSanitize(t *testing.T) {
	got := sanitize("Te st/..__++")
	if got != "Te_st_______" {
		t.Fatalf("unexpected sanitize result: %s", got)
	}
}

func TestParseDuration(t *testing.T) {
	if d := parseDuration("1", "02", "03.5"); d != 3723.5 {
		t.Fatalf("unexpected duration: %f", d)
	}
}

func TestHandlePresets(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/presets", nil)
	rec := httptest.NewRecorder()
	handlePresets(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d", rec.Code)
	}
	var presets []map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &presets); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	found := false
	for _, p := range presets {
		if p["id"] == "h264" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected h264 preset")
	}
}

func TestHandleListFiles(t *testing.T) {
	restore := withTempDirs(t)
	defer restore()
	resetState(t)

	if err := os.WriteFile(filepath.Join(uploadDir, "a.txt"), []byte("x"), 0644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/files", nil)
	rec := httptest.NewRecorder()
	handleListFiles(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d", rec.Code)
	}
	var files []string
	if err := json.Unmarshal(rec.Body.Bytes(), &files); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(files) != 1 || files[0] != "a.txt" {
		t.Fatalf("unexpected files: %v", files)
	}
}

func TestHandleUpload(t *testing.T) {
	restore := withTempDirs(t)
	defer restore()
	resetState(t)

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	fw, err := writer.CreateFormFile("file", "test.txt")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := io.WriteString(fw, "hello"); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/upload", &buf)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	handleUpload(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d", rec.Code)
	}
	var resp map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if resp["filename"] == "" {
		t.Fatalf("missing filename in response")
	}
	if _, err := os.Stat(filepath.Join(uploadDir, resp["filename"])); err != nil {
		t.Fatalf("uploaded file not found: %v", err)
	}
}

func TestHandleConvertMissingInput(t *testing.T) {
	restore := withTempDirs(t)
	defer restore()
	resetState(t)

	body := `{"input_file":"missing.mp4","output_name":"out","preset":"mp3","custom_args":""}`
	req := httptest.NewRequest(http.MethodPost, "/api/convert", strings.NewReader(body))
	rec := httptest.NewRecorder()
	handleConvert(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleConvertWithFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not found in PATH")
	}
	restore := withTempDirs(t)
	defer restore()
	resetState(t)

	inputName := "input.wav"
	inputPath := filepath.Join(uploadDir, inputName)
	gen := exec.Command("ffmpeg", "-y", "-f", "lavfi", "-i", "sine=frequency=1000:duration=0.5", "-c:a", "pcm_s16le", inputPath)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("generate input: %v, output: %s", err, string(out))
	}

	body := `{"input_file":"` + inputName + `","output_name":"out","preset":"mp3","custom_args":""}`
	req := httptest.NewRequest(http.MethodPost, "/api/convert", strings.NewReader(body))
	rec := httptest.NewRecorder()
	handleConvert(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d", rec.Code)
	}
	var resp map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	jobID := resp["job_id"]
	if jobID == "" {
		t.Fatalf("missing job_id")
	}

	timeout := time.After(10 * time.Second)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-timeout:
			t.Fatalf("timeout waiting for job")
		case <-tick.C:
			jobsLock.RLock()
			job := jobs[jobID]
			jobsLock.RUnlock()
			if job == nil {
				continue
			}
			if job.Status == "running" {
				continue
			}
			if job.Status == "error" {
				t.Fatalf("ffmpeg error: %s", job.Error)
			}
			if job.OutputFile == "" {
				t.Fatalf("missing output file")
			}
			if _, err := os.Stat(filepath.Join(outputDir, job.OutputFile)); err != nil {
				t.Fatalf("output file not found: %v", err)
			}
			return
		}
	}
}
