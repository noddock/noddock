// 说话结束 → 把 base64 音频 + 状态写回节点参数（PATCH /param），下游接 ASR 节点。
function voiceCapture() {
  const START_FRAMES = 2; // 连续 2 帧超阈值 → 开始录音（防单帧毛刺）
  const MIN_SPEECH_FRAMES = 4; // 最短说话时长 ~200ms（< 此值视为短噪声，丢弃）
  const END_FRAMES = 12; // ~600ms 低于阈值 → 结束
  return {
    listening: false,
    status: "idle",
    rms: 0,
    threshold: 0.05,
    logs: [],

    _ctx: null,
    _analyser: null,
    _stream: null,
    _rec: null,
    _chunks: [],
    _recording: false,
    _spk: 0,
    _sil: 0,
    _dataBuf: null, // 复用的时域数据 buffer（start 时分配一次，避免每 tick new）
    _recRmsHistory: [], // 录音期间的 RMS 序列（给 LLM 分析语气/重音/距离）

    init() {},

    log(msg) {
      this.logs.unshift(`[${new Date().toLocaleTimeString()}] ${msg}`);
      if (this.logs.length > 40) this.logs.pop();
    },

    async start() {
      try {
        this._stream = await navigator.mediaDevices.getUserMedia({
          audio: {
            echoCancellation: true,
            noiseSuppression: true,
            autoGainControl: true,
          },
        });
      } catch (e) {
        this.log("getUserMedia failed: " + e.message);
        return;
      }
      this._ctx = new (window.AudioContext || window.webkitAudioContext)();
      // WKWebView 的 AudioContext 常默认 suspended，必须显式 resume 才有数据
      if (this._ctx.state !== "running") {
        await this._ctx.resume();
      }
      const src = this._ctx.createMediaStreamSource(this._stream);
      this._analyser = this._ctx.createAnalyser();
      this._analyser.fftSize = 1024;
      this._dataBuf = new Float32Array(this._analyser.fftSize); // 分配一次，复用
      src.connect(this._analyser);
      this.listening = true;
      this.status = "listening";
      // iframe 里 requestAnimationFrame 可能被节流/不触发，用 setInterval（~20fps）
      this._timer = setInterval(() => this._tick(), 50);
    },

    stop() {
      if (this._timer) {
        clearInterval(this._timer);
        this._timer = null;
      }
      if (this._rec && this._rec.state !== "inactive") this._rec.stop();
      if (this._stream) this._stream.getTracks().forEach((t) => t.stop());
      if (this._ctx) this._ctx.close();
      this._ctx = this._analyser = this._stream = null;
      this._dataBuf = null; // 释放 buffer
      this._recording = false;
      this.listening = false;
      this.status = "idle";
    },

    _getRMS() {
      const data = this._dataBuf; // 复用 buffer，零分配
      this._analyser.getFloatTimeDomainData(data);
      let sum = 0;
      for (let i = 0; i < data.length; i++) sum += data[i] * data[i];
      return Math.sqrt(sum / data.length);
    },

    _tick() {
      if (!this.listening) return;
      const rms = this._getRMS();
      this.rms = rms;

      if (!this._recording) {
        // 连续 START_FRAMES 帧超阈值才录（防单帧毛刺）
        if (rms > this.threshold) {
          if (++this._spk >= START_FRAMES) this._startRec(rms);
        } else this._spk = 0;
      } else {
        // 录音中：记录 RMS 序列 + 统计说话帧数（给 LLM 分析 / 过滤短噪声）
        this._recRmsHistory.push(rms);
        if (rms > this.threshold) this._speechFrames++;
        if (rms < this.threshold) {
          this._sil++;
          if (this._sil >= END_FRAMES) this._stopRec();
        } else this._sil = 0;
      }
    },

    _startRec(rms) {
      this._recording = true;
      this._chunks = [];
      this._recRmsHistory = []; // 重置录音期间 RMS 序列
      this._speechFrames = 0; // 重置说话帧数计数
      const mime = MediaRecorder.isTypeSupported("audio/webm")
        ? "audio/webm"
        : "";
      this._rec = new MediaRecorder(
        this._stream,
        mime ? { mimeType: mime } : undefined,
      );
      this._rec.ondataavailable = (e) => {
        if (e.data.size > 0) this._chunks.push(e.data);
      };
      this._rec.onstop = () => this._onRecStop();
      this._rec.start();
      this._spk = 0;
      this._sil = 0;
      this.status = "recording";
    },

    _stopRec() {
      if (!this._recording) return;
      this._recording = false;
      this.status = "processing";
      if (this._rec && this._rec.state !== "inactive") this._rec.stop();
    },

    async _onRecStop() {
      const blob = new Blob(this._chunks, {
        type: this._rec?.mimeType || "audio/webm",
      });
      this._chunks = [];
      if (blob.size === 0) {
        this.status = "listening";
        return;
      }

      // 短噪声过滤：说话帧数 < MIN_SPEECH_FRAMES（~200ms）→ 丢弃，不写回
      if (this._speechFrames < MIN_SPEECH_FRAMES) {
        this._recRmsHistory = [];
        this.status = "listening";
        return;
      }

      // base64 → 写回节点参数（audio + status + rms_history），用 sandbox.js 的 __setValue
      const b64 = await this._blobToB64(blob);
      // RMS 序列：保留 4 位小数（减小体积），可用于给 LLM 分析语气/重音/距离
      const rmsSeq = this._recRmsHistory.map((v) => +v.toFixed(4));
      try {
        await __setValue("audio", b64);
        // await __setValue("status", "captured");
        // await __setValue("rms_history", JSON.stringify(rmsSeq));
        // 录音结束 → 运行指定工作流（capture_workflow 参数，从 __params 读最新值）
        const wf = (window.__params && window.__params.capture_workflow) || "";
        if (wf) await __runWorkflow(wf);
      } catch (e) {
        this.log("failed: " + e.message);
      }
      this._recRmsHistory = [];
      this.status = "listening";
    },

    _blobToB64(blob) {
      return new Promise((resolve, reject) => {
        const fr = new FileReader();
        fr.onload = () => resolve(fr.result.split(",")[1]);
        fr.onerror = reject;
        fr.readAsDataURL(blob);
      });
    },

    destroy() {
      this.stop();
    },
  };
}
