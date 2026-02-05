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
		OutputExt  string `json:"output_ext"`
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
	outputExt := getOutputExt(req.Preset, req.CustomArgs, req.OutputExt)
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
		"aac-eld-adts":  {"-i", input, "-c:a", "libfdk_aac", "-profile:a", "aac_eld", "-b:a", "64k", "-y", output},
		"aac-eld-sbr":   {"-i", input, "-c:a", "libfdk_aac", "-profile:a", "aac_eld", "-eld_sbr", "1", "-b:a", "48k", "-y", output},
		"aac-he":        {"-i", input, "-c:a", "libfdk_aac", "-profile:a", "aac_he", "-b:a", "64k", "-y", output},
		"aac-hev2":      {"-i", input, "-c:a", "libfdk_aac", "-profile:a", "aac_he_v2", "-b:a", "32k", "-y", output},
		"aac-128":       {"-i", input, "-c:a", "aac", "-b:a", "128k", "-y", output},
		"mp3":           {"-i", input, "-c:a", "libmp3lame", "-q:a", "2", "-y", output},
		"mp3-320":       {"-i", input, "-c:a", "libmp3lame", "-b:a", "320k", "-y", output},
		"opus":          {"-i", input, "-c:a", "libopus", "-b:a", "128k", "-y", output},
		"opus-64":       {"-i", input, "-c:a", "libopus", "-b:a", "64k", "-y", output},
		"flac":          {"-i", input, "-c:a", "flac", "-compression_level", "5", "-y", output},
		"wav":           {"-i", input, "-c:a", "pcm_s16le", "-y", output},
		"ogg":           {"-i", input, "-c:a", "libvorbis", "-q:a", "5", "-y", output},
		"h264":          {"-i", input, "-c:v", "libx264", "-preset", "medium", "-crf", "23", "-c:a", "aac", "-y", output},
		"h264-fast":     {"-i", input, "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-c:a", "aac", "-y", output},
		"h264-hq":       {"-i", input, "-c:v", "libx264", "-preset", "slow", "-crf", "18", "-c:a", "aac", "-y", output},
		"h264-720p":     {"-i", input, "-vf", "scale=-2:720", "-c:v", "libx264", "-preset", "medium", "-crf", "23", "-c:a", "aac", "-y", output},
		"h264-1080p":    {"-i", input, "-vf", "scale=-2:1080", "-c:v", "libx264", "-preset", "medium", "-crf", "23", "-c:a", "aac", "-y", output},
		"h264-web":      {"-i", input, "-c:v", "libx264", "-preset", "medium", "-crf", "23", "-c:a", "aac", "-movflags", "+faststart", "-y", output},
		"h265":          {"-i", input, "-c:v", "libx265", "-preset", "medium", "-crf", "28", "-c:a", "aac", "-y", output},
		"h265-hq":       {"-i", input, "-c:v", "libx265", "-preset", "slow", "-crf", "24", "-c:a", "aac", "-y", output},
		"vp9":           {"-i", input, "-c:v", "libvpx-vp9", "-crf", "30", "-b:v", "0", "-c:a", "libopus", "-y", output},
		"vp8":           {"-i", input, "-c:v", "libvpx", "-crf", "10", "-b:v", "1M", "-c:a", "libvorbis", "-y", output},
		"gif":           {"-i", input, "-vf", "fps=15,scale=640:-1:flags=lanczos", "-gifflags", "+transdiff", "-y", output},
		"extract-audio": {"-i", input, "-vn", "-c:a", "copy", "-y", output},
	}

	if args, ok := presets[preset]; ok {
		return args
	}
	return []string{"-i", input, "-y", output}
}

func getOutputExt(preset, custom, outputExt string) string {
	if preset == "custom" {
		if ext := normalizeOutputExt(outputExt); ext != "" {
			return ext
		}
		if custom != "" {
			lower := strings.ToLower(custom)
			if hasFormatFlag(lower, "adts") {
				return ".adts"
			}
			if strings.Contains(lower, ".m4a") {
				return ".m4a"
			}
			if strings.Contains(lower, ".mp3") {
				return ".mp3"
			}
			if strings.Contains(lower, ".adts") {
				return ".adts"
			}
			if strings.Contains(lower, ".opus") {
				return ".opus"
			}
			if strings.Contains(lower, ".flac") {
				return ".flac"
			}
			if strings.Contains(lower, ".wav") {
				return ".wav"
			}
			if strings.Contains(lower, ".ogg") {
				return ".ogg"
			}
			if strings.Contains(lower, ".gif") {
				return ".gif"
			}
			if strings.Contains(lower, ".webm") {
				return ".webm"
			}
			return ".mp4"
		}
		return ".mp4"
	}
	exts := map[string]string{
		"aac-eld": ".m4a", "aac-eld-sbr": ".m4a", "aac-he": ".m4a", "aac-hev2": ".m4a",
		"aac-128": ".m4a", "mp3": ".mp3", "mp3-320": ".mp3", "opus": ".opus", "opus-64": ".opus",
		"flac": ".flac", "wav": ".wav", "ogg": ".ogg", "vp9": ".webm", "vp8": ".webm",
		"gif": ".gif", "extract-audio": ".m4a",
	}
	if ext, ok := exts[preset]; ok {
		return ext
	}
	return ".mp4"
}

func normalizeOutputExt(ext string) string {
	ext = strings.ToLower(strings.TrimSpace(ext))
	if ext == "" {
		return ""
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	allowed := map[string]bool{
		".m4a": true, ".mp3": true, ".adts": true, ".opus": true, ".flac": true, ".wav": true,
		".ogg": true, ".gif": true, ".webm": true, ".mp4": true,
	}
	if !allowed[ext] {
		return ""
	}
	return ext
}

func hasFormatFlag(args, format string) bool {
	fields := strings.Fields(args)
	for i := 0; i < len(fields); i++ {
		if fields[i] == "-f" && i+1 < len(fields) && fields[i+1] == format {
			return true
		}
		if strings.HasPrefix(fields[i], "-f") && strings.TrimPrefix(fields[i], "-f") == format {
			return true
		}
	}
	return false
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
		{"id": "aac-eld", "name": "AAC-ELD (Low Delay)", "desc": "FaceTime quality, 64kbps", "ext": ".m4a"},
		{"id": "aac-eld-adts", "name": "AAC-ELD (Low Delay) ADTS", "desc": "FaceTime quality, 64kbps", "ext": ".adts"},
		{"id": "aac-eld-sbr", "name": "AAC-ELD + SBR", "desc": "Ultra low bitrate, 48kbps", "ext": ".m4a"},
		{"id": "aac-he", "name": "AAC-HE v1", "desc": "High efficiency, 64kbps", "ext": ".m4a"},
		{"id": "aac-hev2", "name": "AAC-HE v2", "desc": "Stereo optimized, 32kbps", "ext": ".m4a"},
		{"id": "aac-128", "name": "AAC 128kbps", "desc": "Standard audio", "ext": ".m4a"},
		{"id": "mp3", "name": "MP3 (VBR)", "desc": "Compatible everywhere", "ext": ".mp3"},
		{"id": "mp3-320", "name": "MP3 320kbps", "desc": "High bitrate", "ext": ".mp3"},
		{"id": "opus", "name": "Opus", "desc": "Best quality/size, 128kbps", "ext": ".opus"},
		{"id": "opus-64", "name": "Opus 64kbps", "desc": "Smaller size", "ext": ".opus"},
		{"id": "flac", "name": "FLAC", "desc": "Lossless audio", "ext": ".flac"},
		{"id": "wav", "name": "WAV PCM", "desc": "Uncompressed", "ext": ".wav"},
		{"id": "ogg", "name": "Ogg Vorbis", "desc": "Open audio", "ext": ".ogg"},
		{"id": "h264", "name": "H.264/AAC", "desc": "Universal video", "ext": ".mp4"},
		{"id": "h264-fast", "name": "H.264 Fast", "desc": "Faster encode", "ext": ".mp4"},
		{"id": "h264-hq", "name": "H.264 High Quality", "desc": "Lower CRF", "ext": ".mp4"},
		{"id": "h264-720p", "name": "H.264 720p", "desc": "Downscale to 720p", "ext": ".mp4"},
		{"id": "h264-1080p", "name": "H.264 1080p", "desc": "Downscale to 1080p", "ext": ".mp4"},
		{"id": "h264-web", "name": "H.264 Web", "desc": "Faststart for web", "ext": ".mp4"},
		{"id": "h265", "name": "H.265/AAC", "desc": "Better compression", "ext": ".mp4"},
		{"id": "h265-hq", "name": "H.265 High Quality", "desc": "Lower CRF", "ext": ".mp4"},
		{"id": "vp9", "name": "VP9/Opus", "desc": "WebM format", "ext": ".webm"},
		{"id": "vp8", "name": "VP8/Vorbis", "desc": "Legacy WebM", "ext": ".webm"},
		{"id": "gif", "name": "GIF 640px", "desc": "Animated GIF", "ext": ".gif"},
		{"id": "extract-audio", "name": "Extract Audio", "desc": "Copy audio stream", "ext": ".m4a"},
		{"id": "custom", "name": "Custom Command", "desc": "Full FFmpeg control", "ext": ""},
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
