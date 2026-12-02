package nodes

import (
	"sync"

	"github.com/google/uuid"
	"github.com/noddock/noddock/runtime/eventbus"
	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/logger"
	"github.com/noddock/noddock/runtime/manager"
	"github.com/noddock/noddock/runtime/tool"
)

func init() {
	param_audio_in := graph.Parameter{
		ID:      "audio_in",
		Kind:    graph.ParamStream,
		Connect: []graph.ParamConnect{graph.ConnInput},
	}
	param_format := graph.Parameter{
		ID:      "format",
		Kind:    graph.ParamString,
		Default: "audio/wav",
	}

	param_info := graph.Parameter{
		ID:      "info",
		Kind:    graph.ParamJSON,
		Default: `{"start":"", "end":"", "interrupted":false}`,
		Connect: []graph.ParamConnect{graph.ConnOutput},
	}

	manager.Register(&graph.NodeSpec{
		ID:          "Audio--AudioStreamViewer",
		Name:        "Audio Stream Viewer",
		Description: `Preview an audio stream in the sandbox window. \n Requires a PCM WAV stream. \n \n The stream is provided to HTML via a Wails binary Stream (wails.Stream("audio")), since raw data is []byte and the event bus / SSE transport text (base64) which is a bad trade.`,
		Plist: []*graph.Parameter{
			&param_audio_in,
			&param_format,
			&param_info,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			in := ctx.Get(param_audio_in.ID).(*graph.Stream[[]byte])
			if !in.IsOpen() {
				return nil
			}

			// 1. 建全局二进制通道并注册（StreamAudioHandler 按 key 读取，经 wails.Stream("audio") 转发）
			key := uuid.NewString()
			binCh := make(chan []byte, 64)
			mime := ctx.Get(param_format.ID).(string)
			eventbus.AudioBus.Register(key, &eventbus.AudioStream{Ch: binCh, Mime: mime})
			defer eventbus.AudioBus.Delete(key)
			var closeOnce sync.Once
			closeBinCh := func() { closeOnce.Do(func() { close(binCh) }) }
			defer closeBinCh()

			// 2. 订阅上游二进制流并 Ready（通知生产者可以推流）
			inCh := in.Subscribe()
			in.Ready()

			// 3. 通知前端：全局音频通道已注册，可开 wails.Stream("audio") 发 key 拉流。
			//    nid = exec id（匹配前端 {{.ID}}），用于多 sandbox 时精确过滤本节点。
			eventbus.Emit(nRT.GetPID(), eventbus.Event{
				Type:    eventbus.EventSseBuildAudio,
				Payload: map[string]any{"key": key, "niid": nRT.GetNIID()},
			})

			// 4. 泵：上游 chunk 原封不动转发到全局通道（不做任何变换/分段）
		pump:
			for {
				select {
				case chunk, ok := <-inCh:
					if !ok {
						break pump // 流关闭，跳出泵循环
					}
					select {
					case binCh <- chunk:
					case <-nRT.GetRtCtx().Done():
						return nRT.GetRtCtx().Err()
					}
				case <-nRT.GetRtCtx().Done():
					return nRT.GetRtCtx().Err()
				}
			}

			// 5. 先关 binCh：触发 StreamAudioHandler 关 wails.Stream 连接 → 前端 conn.onclose
			//    → _waitDone 启动（等排播队列播完）。必须在 WaitHtmlDone 之前，否则前端
			//    要等 binCh 关（节点返回时才关）才知流结束，而节点又在等前端事件 → 死锁。
			logger.Log.Println("[AudioViewer] pump done, closing binCh, key=", key)
			closeBinCh()

			// 6. 等前端回传播放信息（EventHtmlDone，前端播放完毕/被打断时经
			//    POST /project/{pid}/html-done 发）。ctx 取消（停 run）则返回 err，
			//    param_info 保持默认。
			if nRT.DownstreamCount(param_info.ID) > 0 {
				logger.Log.Println("[AudioViewer] waiting for EventHtmlDone...")
				if payload, err := nRT.WaitHtmlDone(); err != nil {
					logger.Log.Println("[AudioViewer] WaitHtmlDone err:", err)
				} else if payload != nil {
					// ParamJSON 要求 json.RawMessage（下游/view_service 做类型断言），用 tool.Any2JsonRaw
					raw := tool.Any2JsonRaw(payload)
					logger.Log.Println("[AudioViewer] got payload, setting param_info:", string(raw))
					ctx.Set(param_info.ID, raw)
				}
			}
			return nil
		},
		ExecProperty: &graph.ExecProperty{
			CustomRenderPath: "/assets/templates/audio_stream_viewer.html",
		},
	})
}
