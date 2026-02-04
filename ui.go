package main

const htmlUI = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>FFmpeg WebUI</title>
<style>
* { box-sizing: border-box; margin: 0; padding: 0; }
body { font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif; background: linear-gradient(135deg, #1a1a2e 0%, #16213e 100%); min-height: 100vh; color: #fff; }
.container { max-width: 900px; margin: 0 auto; padding: 2rem; }
h1 { text-align: center; margin-bottom: 2rem; font-size: 2.5rem; background: linear-gradient(90deg, #00d9ff, #00ff88); -webkit-background-clip: text; -webkit-text-fill-color: transparent; }
.card { background: rgba(255,255,255,0.05); backdrop-filter: blur(10px); border-radius: 16px; padding: 1.5rem; margin-bottom: 1.5rem; border: 1px solid rgba(255,255,255,0.1); }
.card h2 { font-size: 1.2rem; margin-bottom: 1rem; color: #00d9ff; }
.upload-zone { border: 2px dashed rgba(0,217,255,0.3); border-radius: 12px; padding: 3rem; text-align: center; cursor: pointer; transition: all 0.3s; }
.upload-zone:hover, .upload-zone.dragover { border-color: #00d9ff; background: rgba(0,217,255,0.1); }
.upload-zone input { display: none; }
.upload-zone .icon { font-size: 3rem; margin-bottom: 1rem; }
.file-info { background: rgba(0,255,136,0.1); border-radius: 8px; padding: 1rem; margin-top: 1rem; display: none; }
.file-info.show { display: block; }
.presets { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: 0.75rem; }
.preset { background: rgba(255,255,255,0.05); border: 2px solid transparent; border-radius: 10px; padding: 1rem; cursor: pointer; transition: all 0.2s; }
.preset:hover { background: rgba(255,255,255,0.1); }
.preset.selected { border-color: #00d9ff; background: rgba(0,217,255,0.15); }
.preset h3 { font-size: 0.95rem; margin-bottom: 0.3rem; }
.preset p { font-size: 0.8rem; color: #888; }
.custom-args { display: none; margin-top: 1rem; }
.custom-args.show { display: block; }
.custom-args textarea { width: 100%; background: rgba(0,0,0,0.3); border: 1px solid rgba(255,255,255,0.2); border-radius: 8px; padding: 1rem; color: #fff; font-family: monospace; font-size: 0.9rem; resize: vertical; min-height: 80px; }
.custom-args textarea:focus { outline: none; border-color: #00d9ff; }
.custom-args .hint { font-size: 0.8rem; color: #666; margin-top: 0.5rem; }
input[type="text"] { width: 100%; background: rgba(0,0,0,0.3); border: 1px solid rgba(255,255,255,0.2); border-radius: 8px; padding: 0.8rem 1rem; color: #fff; font-size: 1rem; margin-bottom: 1rem; }
input[type="text"]:focus { outline: none; border-color: #00d9ff; }
.btn { background: linear-gradient(90deg, #00d9ff, #00ff88); border: none; border-radius: 10px; padding: 1rem 2rem; font-size: 1.1rem; font-weight: 600; color: #1a1a2e; cursor: pointer; width: 100%; transition: transform 0.2s, box-shadow 0.2s; }
.btn:hover { transform: translateY(-2px); box-shadow: 0 10px 30px rgba(0,217,255,0.3); }
.btn:disabled { opacity: 0.5; cursor: not-allowed; transform: none; }
.progress-container { display: none; margin-top: 1.5rem; }
.progress-container.show { display: block; }
.progress-bar { height: 8px; background: rgba(255,255,255,0.1); border-radius: 4px; overflow: hidden; }
.progress-fill { height: 100%; background: linear-gradient(90deg, #00d9ff, #00ff88); border-radius: 4px; transition: width 0.3s; width: 0%; }
.progress-text { text-align: center; margin-top: 0.5rem; font-size: 0.9rem; color: #888; }
.result { display: none; margin-top: 1.5rem; padding: 1.5rem; background: rgba(0,255,136,0.1); border-radius: 12px; text-align: center; }
.result.show { display: block; }
.result.error { background: rgba(255,0,0,0.1); }
.result a { color: #00ff88; text-decoration: none; font-weight: 600; }
.result a:hover { text-decoration: underline; }
.cmd-preview { background: rgba(0,0,0,0.4); border-radius: 8px; padding: 1rem; margin-top: 1rem; font-family: monospace; font-size: 0.85rem; color: #00d9ff; word-break: break-all; display: none; }
.cmd-preview.show { display: block; }
.logs { max-height: 200px; overflow-y: auto; background: rgba(0,0,0,0.4); border-radius: 8px; padding: 1rem; font-family: monospace; font-size: 0.75rem; color: #888; white-space: pre-wrap; margin-top: 1rem; display: none; }
.logs.show { display: block; }
</style>
</head>
<body>
<div class="container">
<h1>🎬 FFmpeg WebUI</h1>

<div class="card">
<h2>📁 Upload File</h2>
<div class="upload-zone" id="uploadZone">
<div class="icon">📤</div>
<p>Drop file here or click to upload</p>
<p style="color:#666;margin-top:0.5rem">Supports video and audio files up to 500MB</p>
<input type="file" id="fileInput" accept="video/*,audio/*">
</div>
<div class="file-info" id="fileInfo"></div>
</div>

<div class="card">
<h2>⚙️ Output Settings</h2>
<input type="text" id="outputName" placeholder="Output filename (without extension)">
<h2 style="margin-bottom:1rem">🎯 Preset</h2>
<div class="presets" id="presets"></div>
<div class="custom-args" id="customArgs">
<textarea id="customCmd" placeholder="-i {input} -c:a libfdk_aac -profile:a aac_eld -b:a 64k {output}"></textarea>
<p class="hint">Use {input} and {output} as placeholders. Full FFmpeg args without 'ffmpeg' prefix.</p>
</div>
</div>

<div class="card">
<button class="btn" id="convertBtn" disabled>🚀 Convert</button>
<div class="cmd-preview" id="cmdPreview"></div>
<div class="progress-container" id="progressContainer">
<div class="progress-bar"><div class="progress-fill" id="progressFill"></div></div>
<div class="progress-text" id="progressText">Processing...</div>
</div>
<div class="result" id="result"></div>
<div class="logs" id="logs"></div>
</div>
</div>

<script>
let uploadedFile = null;
let selectedPreset = null;

const uploadZone = document.getElementById('uploadZone');
const fileInput = document.getElementById('fileInput');
const fileInfo = document.getElementById('fileInfo');
const presetsDiv = document.getElementById('presets');
const customArgs = document.getElementById('customArgs');
const customCmd = document.getElementById('customCmd');
const convertBtn = document.getElementById('convertBtn');
const progressContainer = document.getElementById('progressContainer');
const progressFill = document.getElementById('progressFill');
const progressText = document.getElementById('progressText');
const result = document.getElementById('result');
const logs = document.getElementById('logs');
const cmdPreview = document.getElementById('cmdPreview');
const outputName = document.getElementById('outputName');

uploadZone.onclick = () => fileInput.click();
uploadZone.ondragover = e => { e.preventDefault(); uploadZone.classList.add('dragover'); };
uploadZone.ondragleave = () => uploadZone.classList.remove('dragover');
uploadZone.ondrop = e => { e.preventDefault(); uploadZone.classList.remove('dragover'); handleFile(e.dataTransfer.files[0]); };
fileInput.onchange = e => handleFile(e.target.files[0]);

async function handleFile(file) {
    if (!file) return;
    const formData = new FormData();
    formData.append('file', file);
    fileInfo.innerHTML = '⏳ Uploading ' + file.name + '...';
    fileInfo.classList.add('show');
    try {
        const res = await fetch('/api/upload', { method: 'POST', body: formData });
        const data = await res.json();
        if (data.error) throw new Error(data.error);
        uploadedFile = data.filename;
        fileInfo.innerHTML = '✅ <strong>' + file.name + '</strong> (' + (file.size/1024/1024).toFixed(2) + ' MB)';
        outputName.value = file.name.replace(/\.[^.]+$/, '');
        updateConvertBtn();
    } catch (e) {
        fileInfo.innerHTML = '❌ Upload failed: ' + e.message;
    }
}

fetch('/api/presets').then(r => r.json()).then(presets => {
    presets.forEach(p => {
        const div = document.createElement('div');
        div.className = 'preset';
        div.innerHTML = '<h3>' + p.name + '</h3><p>' + p.desc + '</p>';
        div.onclick = () => selectPreset(p.id, div);
        presetsDiv.appendChild(div);
    });
});

function selectPreset(id, el) {
    document.querySelectorAll('.preset').forEach(p => p.classList.remove('selected'));
    el.classList.add('selected');
    selectedPreset = id;
    customArgs.classList.toggle('show', id === 'custom');
    updateConvertBtn();
}

function updateConvertBtn() {
    convertBtn.disabled = !uploadedFile || !selectedPreset;
}

convertBtn.onclick = async () => {
    if (!uploadedFile || !selectedPreset) return;
    const body = {
        input_file: uploadedFile,
        output_name: outputName.value || 'output',
        preset: selectedPreset,
        custom_args: selectedPreset === 'custom' ? customCmd.value : ''
    };
    convertBtn.disabled = true;
    progressContainer.classList.add('show');
    progressFill.style.width = '0%';
    progressText.textContent = 'Starting...';
    result.classList.remove('show', 'error');
    logs.classList.remove('show');
    cmdPreview.classList.remove('show');

    try {
        const res = await fetch('/api/convert', {
            method: 'POST',
            headers: {'Content-Type': 'application/json'},
            body: JSON.stringify(body)
        });
        const data = await res.json();
        if (data.error) throw new Error(data.error);
        pollJob(data.job_id);
    } catch (e) {
        progressContainer.classList.remove('show');
        result.classList.add('show', 'error');
        result.innerHTML = '❌ ' + e.message;
        convertBtn.disabled = false;
    }
};

async function pollJob(jobId) {
    const res = await fetch('/api/job/' + jobId);
    const job = await res.json();
    
    cmdPreview.textContent = '$ ' + job.command;
    cmdPreview.classList.add('show');
    
    if (job.status === 'running') {
        progressFill.style.width = job.progress + '%';
        progressText.textContent = 'Processing... ' + job.progress.toFixed(1) + '%';
        setTimeout(() => pollJob(jobId), 500);
    } else if (job.status === 'done') {
        progressFill.style.width = '100%';
        progressText.textContent = 'Complete!';
        result.classList.add('show');
        result.innerHTML = '✅ Done! <a href="/download/' + job.output_file + '" download>Download ' + job.output_file + '</a>';
        convertBtn.disabled = false;
        if (job.output) { logs.textContent = job.output; logs.classList.add('show'); }
    } else {
        progressContainer.classList.remove('show');
        result.classList.add('show', 'error');
        result.innerHTML = '❌ Error: ' + job.error;
        if (job.output) { logs.textContent = job.output; logs.classList.add('show'); }
        convertBtn.disabled = false;
    }
}
</script>
</body>
</html>`
