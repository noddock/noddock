function audioDemo() {
  const CHUNK_SECONDS = 0.5;
  return {
    status: "Waiting for audio stream…",
    playing: false,
    elapsed: 0,
    _key: null,
    _ctx: null,
    _gain: null,
    _buf: null,
    _pos: 0,
    _sampleRate: 0,
    _channels: 0,
    _bits: 0,
    _blockAlign: 0,
    _playing: false,
    _timer: null,
    _hdrDone: false,
    // 播放信息（回传给后端 param_info：start/end/interrupted）
    _playbackStart: null,
    _playbackEnd: null,
    _interrupted: false,

    destroy() {
      // 有活跃流 → finish（interrupted）+ teardown；无流则跳过
      if (this._key) {
        this._finishPlayback(true);
        this._teardown();
      }
    },

    startStream(payload) {
      if (!payload || !payload.key) return;
      // 同一时间只允许一个流：有旧流则先 finish（interrupted）+ teardown；无旧流跳过
      if (this._key) {
        this._finishPlayback(true);
        this._teardown();
      }
      // 重置播放状态（新流独立跟踪）
      this._playbackStart = null;
      this._playbackEnd = null;
      this._interrupted = false;
      this.status = "Connecting…";
      this.playing = false;
      this.elapsed = 0;
      this._buf = null;
      this._pos = 0;
      this._playing = false;
      this._sampleRate = 0;
      this._channels = 0;
      this._bits = 0;
      this._blockAlign = 0;
      this._hdrDone = false;
      this._key = payload.key;
      this._ensureCtx();
      this._streamAndPlay(payload.key);
    },

    _streamAndPlay(key) {
      __startBinaryStream(
        key,
        (bytes) => this._feed(bytes),
        () => {
          // 流结束（后端 channel 关闭）：冲刷尾部 PCM，等排播队列播完收尾
          this._flushTail();
          this._playing = false;
          this.playing = false;
          this._waitDone();
        },
      );
    },

    // ── 数据管道：累积 → 解析头(一次) → 剥头 → 切块排播 ──
    _feed(bytes) {
      if (!this._buf) this._buf = new Uint8Array(0);
      this._buf = this._append(this._buf, bytes);

      // 1. 解析 WAV 头（仅一次）：取采样参数 + data 段起始偏移
      if (!this._hdrDone) {
        const off = this._parseWavHeader();
        if (off < 0) return; // 头未收全，等更多数据
        this._hdrDone = true;
        this._buf = this._buf.subarray(off); // 剥掉头，只剩 PCM
      }

      // 2. 按固定时长切块排播
      const chunkBytes =
        Math.floor(this._sampleRate * CHUNK_SECONDS) * this._blockAlign;
      while (this._buf.length >= chunkBytes) {
        const chunk = this._buf.slice(0, chunkBytes);
        this._buf = this._buf.subarray(chunkBytes);
        this._scheduleChunk(chunk);
      }
    },

    // 解析标准 WAV 头（单段）：取 fmt 参数 + 返回 data 段 PCM 起始偏移；未收全/非 WAV 返回 -1。
    _parseWavHeader() {
      const b = this._buf;
      if (b.length < 12) return -1;
      if (
        !(
          b[0] === 0x52 &&
          b[1] === 0x49 &&
          b[2] === 0x46 &&
          b[3] === 0x46 &&
          b[8] === 0x57 &&
          b[9] === 0x41 &&
          b[10] === 0x56 &&
          b[11] === 0x45
        )
      )
        return -1; // "RIFF....WAVE"
      let p = 12,
        dataOff = -1;
      while (p + 8 <= b.length) {
        const id = String.fromCharCode(b[p], b[p + 1], b[p + 2], b[p + 3]);
        const size =
          b[p + 4] | (b[p + 5] << 8) | (b[p + 6] << 16) | (b[p + 7] << 24);
        if (p + 8 + size > b.length) return -1; // 该 chunk 未收全，等更多数据
        if (id === "fmt ") this._parseFmt(b, p + 8);
        else if (id === "data") {
          dataOff = p + 8;
          break;
        }
        p += 8 + size + (size % 2); // 跳下一 chunk（偶数对齐）
      }
      return this._sampleRate && this._blockAlign && dataOff >= 0
        ? dataOff
        : -1;
    },

    _parseFmt(b, o) {
      const dv = new DataView(b.buffer, b.byteOffset + o, b.length - o);
      const audioFormat = dv.getUint16(0, true);
      this._channels = dv.getUint16(2, true);
      this._sampleRate = dv.getUint32(4, true);
      this._blockAlign = dv.getUint16(12, true);
      this._bits = dv.getUint16(14, true);
      if (
        audioFormat !== 1 ||
        !this._sampleRate ||
        !this._channels ||
        !this._bits
      ) {
        console.warn(
          "[audio] unsupported WAV fmt",
          audioFormat,
          this._sampleRate,
          this._channels,
          this._bits,
        );
      }
    },

    _flushTail() {
      if (this._buf && this._buf.length >= this._blockAlign) {
        this._scheduleChunk(this._buf);
        this._buf = new Uint8Array(0);
      }
    },

    // 排播一段 PCM：建 AudioBuffer → 填声道 → 接在 _pos（上一段结束时刻）后无缝播放。
    _scheduleChunk(pcm) {
      if (!this._ctx) return;
      const n = Math.floor(pcm.length / this._blockAlign);
      if (n <= 0) return;
      const buf = this._ctx.createBuffer(this._channels, n, this._sampleRate);
      for (let c = 0; c < this._channels; c++)
        buf.copyToChannel(this._pcmToFloat(pcm, c), c);
      const src = this._ctx.createBufferSource();
      src.buffer = buf;
      src.connect(this._gain);
      const t = Math.max(this._ctx.currentTime, this._pos);
      src.start(t);
      this._pos = t + buf.duration;
      if (!this._playing) {
        this._playing = true;
        this.playing = true;
        this.status = "Playing…";
        this._startTimer();
        this._playbackStart = new Date().toISOString();
      }
    },

    _pcmToFloat(pcm, ch) {
      const n = Math.floor(pcm.length / this._blockAlign);
      const out = new Float32Array(n);
      const ba = this._blockAlign;
      if (this._bits === 16) {
        const dv = new DataView(pcm.buffer, pcm.byteOffset, pcm.length);
        for (let i = 0; i < n; i++)
          out[i] = dv.getInt16(i * ba + ch * 2, true) / 32768;
      } else if (this._bits === 8) {
        for (let i = 0; i < n; i++) out[i] = (pcm[i * ba + ch] - 128) / 128;
      } else if (this._bits === 32) {
        const dv = new DataView(pcm.buffer, pcm.byteOffset, pcm.length);
        for (let i = 0; i < n; i++)
          out[i] = dv.getFloat32(i * ba + ch * 4, true);
      }
      return out;
    },

    _append(a, b) {
      const out = new Uint8Array(a.length + b.length);
      out.set(a, 0);
      out.set(b, a.length);
      return out;
    },

    // ── 播放控制 ──
    _ensureCtx() {
      if (this._ctx) return;
      const AC = window.AudioContext || window.webkitAudioContext;
      this._ctx = new AC();
      this._gain = this._ctx.createGain();
      this._gain.connect(this._ctx.destination);
    },
    _startTimer() {
      if (this._timer) return;
      this._timer = setInterval(() => {
        if (this._ctx)
          this.elapsed = Math.max(0, this._pos - this._ctx.currentTime);
      }, 250);
    },
    _waitDone() {
      // 等排播队列播完（_pos 追平 currentTime）再置 Done
      const tick = setInterval(() => {
        if (!this._ctx) {
          clearInterval(tick);
          return;
        }
        if (this._pos <= this._ctx.currentTime + 0.05) {
          clearInterval(tick);
          if (this._timer) {
            clearInterval(this._timer);
            this._timer = null;
          }
          this.status = "Done";
          this._finishPlayback(false); // 自然播完
        }
      }, 200);
    },

    // 记录播放结束并发 EventHtmlDone 给后端（interrupted=true 被打断 / false 自然播完）。
    // 仅在播放真正开始过（_playbackStart 非 null）且未记录过时才发。
    _finishPlayback(interrupted) {
      if (this._playbackEnd || !this._playbackStart) return;
      this._playbackEnd = new Date().toISOString();
      this._interrupted = interrupted;
      const info = {
        start: this._playbackStart,
        end: this._playbackEnd,
        interrupted: this._interrupted,
      };
      fetch(`/project/${window.__pid}/html-done`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(info),
      }).catch(() => {});
    },
    toggle() {
      if (!this._ctx) return;
      if (this._ctx.state === "running") {
        this._ctx.suspend();
        this.playing = false;
        this.status = "Paused";
      } else {
        this._ctx.resume();
        this.playing = true;
        this.status = "Playing…";
      }
    },
    // 只清理资源（关 wails.Stream 连接 / AudioContext / 重置状态），不发 POST。
    // 发 POST（_finishPlayback）由调用方（startStream/destroy）在确认有活跃流时决定。
    _teardown() {
      if (this._key) {
        __stopStream(this._key);
        this._key = null;
      }
      if (this._timer) {
        clearInterval(this._timer);
        this._timer = null;
      }
      if (this._ctx) {
        this._ctx.close().catch(() => {});
        this._ctx = null;
        this._gain = null;
      }
      this._buf = null;
      this._pos = 0;
      this._playing = false;
      this.playing = false;
    },
  };
}
