package main

import (
	"bufio"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed www
var uiFS embed.FS

var (
	jobs      = make(map[string]*Job)
	jobsLock  sync.RWMutex
	uploadDir = "./uploads"
	outputDir = "./outputs"
)

type Job struct {
	ID         string  `json:"id"`
	Status     string  `json:"status"`
	Progress   float64 `json:"progress"`
	Command    string  `json:"command"`
	Output     string  `json:"output"`
	Error      string  `json:"error"`
	InputFile  string  `json:"input_file"`
	OutputFile string  `json:"output_file"`
	Duration   float64 `json:"duration"`
}

func main() {
	os.MkdirAll(uploadDir, 0755)
	os.MkdirAll(outputDir, 0755)

	http.HandleFunc("/", serveUI)
	http.HandleFunc("/api/upload", handleUpload)
	http.HandleFunc("/api/convert", handleConvert)
	http.HandleFunc("/api/job/", handleJobStatus)
	http.HandleFunc("/api/presets", handlePresets)
	http.HandleFunc("/download/", handleDownload)
	http.HandleFunc("/api/files", handleListFiles)

	log.Println("FFmpeg WebUI running on :8000")
	log.Fatal(http.ListenAndServe(":8000", nil))
}

func serveUI(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if path == "/" {
		path = "/index.html"
	}

	content, err := uiFS.ReadFile("www" + path)
	if err != nil {
		http.Error(w, "Not found", 404)
		return
	}

	contentType := "text/html"
	switch {
	case strings.HasSuffix(path, ".css"):
		contentType = "text/css"
	case strings.HasSuffix(path, ".js"):
		contentType = "application/javascript"
	}

	w.Header().Set("Content-Type", contentType)
	w.Write(content)
}

func handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", 405)
		return
	}
	r.ParseMultipartForm(500 << 20) // 500MB max
	file, header, err := r.FormFile("file")
	if err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	defer file.Close()

	filename := fmt.Sprintf("%d_%s", time.Now().UnixNano(), header.Filename)
	dst, err := os.Create(filepath.Join(uploadDir, filename))
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer dst.Close()
	io.Copy(dst, file)

	jsonResponse(w, map[string]string{"filename": filename})
}

func handleConvert(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", 405)
		return
	}
	var req struct {
		InputFile  string `json:"input_file"`
		OutputName string `json:"output_name"`
		Preset     string `json:"preset"`
		CustomArgs string `json:"custom_args"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, err.Error(), 400)
		return
	}

	inputPath := filepath.Join(uploadDir, filepath.Base(req.InputFile))
	if _, err := os.Stat(inputPath); os.IsNotExist(err) {
		jsonError(w, "Input file not found", 404)
		return
	}

	jobID := fmt.Sprintf("%d", time.Now().UnixNano())
	outputExt := getOutputExt(req.Preset, req.CustomArgs)
	outputFile := fmt.Sprintf("%s_%s%s", jobID, sanitize(req.OutputName), outputExt)
	outputPath := filepath.Join(outputDir, outputFile)

	args := buildFFmpegArgs(inputPath, outputPath, req.Preset, req.CustomArgs)

	job := &Job{
		ID:         jobID,
		Status:     "running",
		Command:    "ffmpeg " + strings.Join(args, " "),
		InputFile:  req.InputFile,
		OutputFile: outputFile,
	}

	jobsLock.Lock()
	jobs[jobID] = job
	jobsLock.Unlock()

	go runFFmpeg(job, args)

	jsonResponse(w, map[string]string{"job_id": jobID})
}

func buildFFmpegArgs(input, output, preset, custom string) []string {
	if custom != "" {
		// Parse custom args, replace {input} and {output}
		custom = strings.ReplaceAll(custom, "{input}", input)
		custom = strings.ReplaceAll(custom, "{output}", output)
		return strings.Fields(custom)
	}

	presets := map[string][]string{
		"aac-eld":       {"-i", input, "-c:a", "libfdk_aac", "-profile:a", "aac_eld", "-b:a", "64k", "-y", output},
		"aac-eld-sbr":   {"-i", input, "-c:a", "libfdk_aac", "-profile:a", "aac_eld", "-eld_sbr", "1", "-b:a", "48k", "-y", output},
		"aac-he":        {"-i", input, "-c:a", "libfdk_aac", "-profile:a", "aac_he", "-b:a", "64k", "-y", output},
		"aac-hev2":      {"-i", input, "-c:a", "libfdk_aac", "-profile:a", "aac_he_v2", "-b:a", "32k", "-y", output},
		"mp3":           {"-i", input, "-c:a", "libmp3lame", "-q:a", "2", "-y", output},
		"opus":          {"-i", input, "-c:a", "libopus", "-b:a", "128k", "-y", output},
		"h264":          {"-i", input, "-c:v", "libx264", "-preset", "medium", "-crf", "23", "-c:a", "aac", "-y", output},
		"h265":          {"-i", input, "-c:v", "libx265", "-preset", "medium", "-crf", "28", "-c:a", "aac", "-y", output},
		"vp9":           {"-i", input, "-c:v", "libvpx-vp9", "-crf", "30", "-b:v", "0", "-c:a", "libopus", "-y", output},
		"extract-audio": {"-i", input, "-vn", "-c:a", "copy", "-y", output},
	}

	if args, ok := presets[preset]; ok {
		return args
	}
	return []string{"-i", input, "-y", output}
}

func getOutputExt(preset, custom string) string {
	if custom != "" {
		if strings.Contains(custom, ".m4a") {
			return ".m4a"
		}
		if strings.Contains(custom, ".mp3") {
			return ".mp3"
		}
		if strings.Contains(custom, ".opus") {
			return ".opus"
		}
		if strings.Contains(custom, ".webm") {
			return ".webm"
		}
		return ".mp4"
	}
	exts := map[string]string{
		"aac-eld": ".m4a", "aac-eld-sbr": ".m4a", "aac-he": ".m4a", "aac-hev2": ".m4a",
		"mp3": ".mp3", "opus": ".opus", "vp9": ".webm", "extract-audio": ".m4a",
	}
	if ext, ok := exts[preset]; ok {
		return ext
	}
	return ".mp4"
}

func runFFmpeg(job *Job, args []string) {
	cmd := exec.Command("ffmpeg", args...)
	stderr, _ := cmd.StderrPipe()
	cmd.Start()

	durationRe := regexp.MustCompile(`Duration: (\d+):(\d+):(\d+\.\d+)`)
	timeRe := regexp.MustCompile(`time=(\d+):(\d+):(\d+\.\d+)`)

	scanner := bufio.NewScanner(stderr)
	scanner.Split(bufio.ScanLines)
	var output strings.Builder

	for scanner.Scan() {
		line := scanner.Text()
		output.WriteString(line + "\n")

		if job.Duration == 0 {
			if m := durationRe.FindStringSubmatch(line); m != nil {
				job.Duration = parseDuration(m[1], m[2], m[3])
			}
		}
		if m := timeRe.FindStringSubmatch(line); m != nil && job.Duration > 0 {
			current := parseDuration(m[1], m[2], m[3])
			job.Progress = (current / job.Duration) * 100
		}
	}

	err := cmd.Wait()
	jobsLock.Lock()
	job.Output = output.String()
	if err != nil {
		job.Status = "error"
		job.Error = err.Error()
	} else {
		job.Status = "done"
		job.Progress = 100
	}
	jobsLock.Unlock()
}

func parseDuration(h, m, s string) float64 {
	hours, _ := strconv.ParseFloat(h, 64)
	mins, _ := strconv.ParseFloat(m, 64)
	secs, _ := strconv.ParseFloat(s, 64)
	return hours*3600 + mins*60 + secs
}

func handleJobStatus(w http.ResponseWriter, r *http.Request) {
	jobID := strings.TrimPrefix(r.URL.Path, "/api/job/")
	jobsLock.RLock()
	job, ok := jobs[jobID]
	jobsLock.RUnlock()
	if !ok {
		jsonError(w, "Job not found", 404)
		return
	}
	jsonResponse(w, job)
}

func handlePresets(w http.ResponseWriter, r *http.Request) {
	presets := []map[string]string{
		{"id": "aac-eld", "name": "AAC-ELD (Low Delay)", "desc": "FaceTime quality, 64kbps"},
		{"id": "aac-eld-sbr", "name": "AAC-ELD + SBR", "desc": "Ultra low bitrate, 48kbps"},
		{"id": "aac-he", "name": "AAC-HE v1", "desc": "High efficiency, 64kbps"},
		{"id": "aac-hev2", "name": "AAC-HE v2", "desc": "Stereo optimized, 32kbps"},
		{"id": "mp3", "name": "MP3 (VBR)", "desc": "Compatible everywhere"},
		{"id": "opus", "name": "Opus", "desc": "Best quality/size, 128kbps"},
		{"id": "h264", "name": "H.264/AAC", "desc": "Universal video"},
		{"id": "h265", "name": "H.265/AAC", "desc": "Better compression"},
		{"id": "vp9", "name": "VP9/Opus", "desc": "WebM format"},
		{"id": "extract-audio", "name": "Extract Audio", "desc": "Copy audio stream"},
		{"id": "custom", "name": "Custom Command", "desc": "Full FFmpeg control"},
	}
	jsonResponse(w, presets)
}

func handleDownload(w http.ResponseWriter, r *http.Request) {
	filename := filepath.Base(strings.TrimPrefix(r.URL.Path, "/download/"))
	path := filepath.Join(outputDir, filename)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		http.Error(w, "File not found", 404)
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename="+filename)
	http.ServeFile(w, r, path)
}

func handleListFiles(w http.ResponseWriter, r *http.Request) {
	files, _ := filepath.Glob(filepath.Join(uploadDir, "*"))
	var result []string
	for _, f := range files {
		result = append(result, filepath.Base(f))
	}
	jsonResponse(w, result)
}

func sanitize(s string) string {
	re := regexp.MustCompile(`[^a-zA-Z0-9_-]`)
	return re.ReplaceAllString(s, "_")
}

func jsonResponse(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(data)
}

func jsonError(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
