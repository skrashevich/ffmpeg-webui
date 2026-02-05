let uploadedFile = null;
let selectedPreset = null;
let presetsById = {};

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
const outputFormat = document.getElementById('outputFormat');
const outputFormatHint = document.getElementById('outputFormatHint');
const outputFormatSelect = document.getElementById('outputFormatSelect');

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
        presetsById[p.id] = p;
        const div = document.createElement('div');
        div.className = 'preset';
        const extLabel = p.ext ? p.ext : 'custom';
        const extClass = p.ext ? '' : ' custom';
        div.innerHTML = '<div class="preset-title"><h3>' + p.name + '</h3><span class="preset-ext' + extClass + '">' + extLabel + '</span></div><p>' + p.desc + '</p>';
        div.onclick = () => selectPreset(p.id, div);
        presetsDiv.appendChild(div);
    });
});

function selectPreset(id, el) {
    document.querySelectorAll('.preset').forEach(p => p.classList.remove('selected'));
    el.classList.add('selected');
    selectedPreset = id;
    customArgs.classList.toggle('show', id === 'custom');
    updateFormatSelectState();
    updateOutputFormat();
    updateConvertBtn();
}

function updateConvertBtn() {
    convertBtn.disabled = !uploadedFile || !selectedPreset;
}

function updateFormatSelectState() {
    const isCustom = selectedPreset === 'custom';
    outputFormatSelect.classList.toggle('hidden', !isCustom);
    outputFormatSelect.disabled = !isCustom;
}

function getCustomExtInfo(cmd) {
    const lower = (cmd || '').toLowerCase();
    if (/(^|\s)-f\s+adts(\s|$)/.test(lower)) {
        return { ext: '.adts', hint: 'from -f adts' };
    }
    const exts = ['.m4a', '.mp3', '.adts', '.opus', '.flac', '.wav', '.ogg', '.gif', '.webm', '.mp4'];
    for (const ext of exts) {
        if (lower.includes(ext)) {
            return { ext, hint: 'from custom args' };
        }
    }
    return { ext: '.mp4', hint: 'default unless another extension is set in args' };
}

function updateOutputFormat() {
    if (!selectedPreset) {
        outputFormat.textContent = '—';
        outputFormatHint.textContent = '';
        outputFormat.classList.remove('custom');
        return;
    }
    if (selectedPreset === 'custom') {
        const explicitExt = outputFormatSelect.value;
        if (explicitExt) {
            outputFormat.textContent = explicitExt;
            outputFormatHint.textContent = 'selected format';
        } else {
            const info = getCustomExtInfo(customCmd.value);
            outputFormat.textContent = info.ext;
            outputFormatHint.textContent = info.hint;
        }
        outputFormat.classList.add('custom');
        return;
    }
    const preset = presetsById[selectedPreset];
    outputFormat.textContent = preset && preset.ext ? preset.ext : '.mp4';
    outputFormatHint.textContent = 'from preset';
    outputFormat.classList.remove('custom');
}

customCmd.addEventListener('input', () => {
    if (selectedPreset === 'custom') updateOutputFormat();
});

outputFormatSelect.addEventListener('change', () => {
    if (selectedPreset === 'custom') updateOutputFormat();
});

convertBtn.onclick = async () => {
    if (!uploadedFile || !selectedPreset) return;
    const body = {
        input_file: uploadedFile,
        output_name: outputName.value || 'output',
        preset: selectedPreset,
        custom_args: selectedPreset === 'custom' ? customCmd.value : '',
        output_ext: selectedPreset === 'custom' ? outputFormatSelect.value : ''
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
