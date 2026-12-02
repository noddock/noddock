package nodes

import (
	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

// Audio--Voice--Capture 全双工语音采集节点（原型）。
// VAD + 录音在 sandbox 模板里做（浏览器 getUserMedia/AudioContext/MediaRecorder），
// 模板把录到的音频(base64)和状态写回节点参数（PATCH /param）。
// 本节点 Run 只做透传：把模板写入的 audio/status 输出给下游（接 ASR 节点转写）。
func init() {
	param_audio := graph.Parameter{
		ID:      "audio",
		Name:    "audio (base64)",
		Kind:    graph.ParamString,
		Default: "",
		Connect: []graph.ParamConnect{graph.ConnOutput},
	}
	param_capture_workflow := graph.Parameter{
		ID:      "capture_workflow",
		Kind:    graph.ParamString,
		Default: "",
	}
	param_status := graph.Parameter{
		ID:      "status",
		Kind:    graph.ParamString,
		Default: "idle",
		Connect: []graph.ParamConnect{graph.ConnOutput},
	}
	param_rmsHistory := graph.Parameter{
		ID:      "rms_history",
		Kind:    graph.ParamString,
		Default: "[]",
		Connect: []graph.ParamConnect{graph.ConnOutput},
	}

	manager.Register(&graph.NodeSpec{
		ID:          "Audio--AudioCapturer",
		Name:        "Audio Capturer",
		Description: "Full-duplex voice capture (prototype): the sandbox runs energy-VAD + MediaRecorder. \n When speech ends, the template writes the recorded audio (base64) + status + rms_history back to this node. \n audio: recorded segment (base64 webm). \n status: idle|listening|recording|processing|captured. \n rms_history: JSON array of RMS values during the recording (for LLM to infer tone/emphasis/distance).",
		Plist: []*graph.Parameter{
			&param_audio,
			&param_capture_workflow,
			&param_status,
			&param_rmsHistory,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			audioBase64 := ctx.Get(param_audio.ID).(string)
			status := ctx.Get(param_status.ID).(string)
			rms := ctx.Get(param_rmsHistory.ID).(string)

			ctx.Set(param_audio.ID, audioBase64)
			ctx.Set(param_status.ID, status)
			ctx.Set(param_rmsHistory.ID, rms)

			return nil
		},
		ExecProperty: &graph.ExecProperty{
			CustomRenderPath: "/assets/templates/audio_capturer.html",
		},
	})
}
