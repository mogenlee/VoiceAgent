# Voice Agent

[![Go Reference](https://pkg.go.dev/badge/github.com/mogenlee/VoiceAgent.svg)](https://pkg.go.dev/github.com/mogenlee/VoiceAgent)
[![Go Version](https://img.shields.io/badge/Go-%3E%3D1.26-blue)](https://go.dev/dl/)

Go 实时语音 Agent 编排内核。项目借鉴 [Sonata](https://github.com/omeyang/Sonata) 的 Provider + Session + FSM 设计，将媒体传输、AI 提供商和业务对话逻辑拆开，便于接入 LiveKit、WebSocket、电话网关或其他音频来源。

```text
Transport.AudioIn()
        │ PCM16 音频帧
        ▼
Session.eventLoop ──► ASR 流 ──► DialogEngine ──► TTS ──► Transport.PlayAudio()
        │                 ▲             │                │
        └── VAD / FSM / barge-in / 超时保护 ────────────────┘
```

> 当前仓库提供通用会话内核和 WebSocket Transport 适配器，暂未内置 LiveKit SDK 适配器。接入 LiveKit 时，实现 `session.Transport` 即可复用会话编排逻辑。

## 目录

- [特性](#特性)
- [安装](#安装)
- [快速开始](#快速开始)
- [Provider 接口](#provider-接口)
- [媒体状态机](#媒体状态机)
- [WebSocket 音频协议](#websocket-音频协议)
- [音频和 VAD 示例](#音频和-vad-示例)
- [配置参考](#配置参考)
- [错误、事件和 Metrics](#错误事件和-metrics)
- [构建与测试](#构建与测试)
- [接入注意事项](#接入注意事项)
- [项目结构](#项目结构)
- [鸣谢](#鸣谢)
- [许可证](#许可证)

## 特性

- **流式会话编排**：音频输入、流式 ASR、流式对话回复、逐句 TTS 和音频播放由一个 `Session` 驱动。
- **传输层解耦**：`Transport` 只负责收发音频；当前内置 `adapters/websocket`，LiveKit/电话网关可自行实现同一接口。
- **媒体状态机**：`mediafsm` 使用表驱动转换，提供 APP 和电话两套默认状态表，也支持自定义转换规则。
- **barge-in**：AI 播放期间检测到约 200ms 连续人声后，取消 TTS、停止播放并切回用户说话状态。
- **静默和时长保护**：支持首次静默、连续静默和最大会话时长限制。
- **可插拔 AI Provider**：ASR、LLM、TTS、对话引擎均由接口定义，不绑定具体厂商。
- **音频工具**：提供 8kHz/16kHz 重采样、能量检测、WebRTC VAD、PCM 转换和 WAV 头生成。
- **可观测性**：会话事件日志、结构化 Provider 错误和可选 Metrics 接口。

## 安装

```bash
go get github.com/mogenlee/VoiceAgent
```

```go
import (
	"github.com/mogenlee/VoiceAgent/aiface"
	"github.com/mogenlee/VoiceAgent/mediafsm"
	"github.com/mogenlee/VoiceAgent/session"
)
```

发布新版本时，请为仓库打上语义化版本 tag（如 `v0.1.0`），`go get` 才能解析到对应版本；在 v1.0.0 之前引入破坏性变更时，可以使用 `/v2`、`/v3` 形式的主版本后缀。

## 快速开始

### 环境要求

- Go 1.26+
- 音频：单声道、16-bit little-endian PCM
- 默认输入采样率：8kHz
- 默认 ASR 采样率：16kHz（Session 会自动将 8kHz 输入重采样到 16kHz）

仓库没有内置 `main` 或 Provider 实现。产品层需要提供 `ASRProvider`、`DialogEngine`、`TTSProvider` 和 `Transport`，然后启动一个 Session。

### 最小会话接入

下面的代码展示完整的组装顺序；`myASR`、`myDialogue`、`myTTS` 和 `myTransport` 是产品自己的实现。

```go
package main

import (
	"context"
	"log/slog"

	"github.com/mogenlee/VoiceAgent/aiface"
	"github.com/mogenlee/VoiceAgent/mediafsm"
	"github.com/mogenlee/VoiceAgent/session"
)

func runSession(ctx context.Context, myTransport session.Transport,
	myASR aiface.ASRProvider, myDialogue aiface.DialogEngine,
	myTTS aiface.TTSProvider) (*session.Result, error) {

	cfg := session.Config{
		SessionID: "room-001-user-001",
		Transport: myTransport,
		ASR:       myASR,
		Dialogue:  myDialogue,
		TTS:       myTTS,
		ASRCfg: aiface.ASRConfig{
			Model:      "your-asr-model",
			SampleRate: 16000,
			Language:   "zh-CN",
		},
		LLMCfg: aiface.LLMConfig{
			Model:       "your-llm-model",
			MaxTokens:   512,
			Temperature: 0.3,
			TimeoutMs:   8000,
		},
		TTSCfg: aiface.TTSConfig{
			Model:      "your-tts-model",
			Voice:      "your-voice",
			SampleRate: 16000,
		},
		Protection: session.ProtectionConfig{
			MaxDurationSec:         300,
			MaxSilenceSec:          15,
			FirstSilenceTimeoutSec: 6,
		},
		Transitions:          mediafsm.AppTransitions(),
		InputSampleRate:      8000,
		ASRSampleRate:        16000,
		EnergyThresholdDBFS:  -35,
		Logger:               slog.Default(),
	}

	s := session.New(cfg)

	// AppTransitions 从 Idle 开始，必须先通知"会话已建立"。
	if err := s.FSM().Handle(mediafsm.EvAnswer); err != nil {
		return nil, err
	}

	result, err := s.Run(ctx)
	_ = myTransport.Close()
	return result, err
}
```

### Session 生命周期

1. 预热实现了 `aiface.Warmer` 的 Provider。
2. 调用 `DialogEngine.Opening()`，启动 ASR 流并播放开场白。
3. 开场白结束后进入 `WaitingUser`，音频帧被送入 ASR。
4. 收到 `ASREvent{IsFinal: true}` 后调用 `DialogEngine.ProcessStream`。
5. 对话引擎返回的句段会按顺序调用 `TTS.Synthesize`，再交给 `Transport.PlayAudio`。
6. 输入通道关闭、上下文取消或保护阈值触发后结束会话并返回 `session.Result`。

`Transport`、`Dialogue` 等关键依赖不能为 nil。ASR 或 TTS 为 nil 适合单元测试和无音频降级场景，生产接入应提供完整实现。

## Provider 接口

### ASR

ASR Provider 为每个会话创建一个流：

```go
type ASRProvider interface {
	StartStream(context.Context, ASRConfig) (ASRStream, error)
}

type ASRStream interface {
	FeedAudio(context.Context, []byte) error
	Events() <-chan ASREvent
	Close() error
}
```

`FeedAudio` 接收 PCM16 LE 音频；`Events` 应在结束时关闭。只有 `IsFinal == true` 且 `Text` 非空的事件会触发一轮对话。`Confidence` 和 `LatencyMs` 会保留在事件中，便于产品层做质量和延迟统计。

### DialogEngine

`Session` 依赖的是业务对话接口，而不是某个具体 LLM：

```go
type DialogEngine interface {
	Opening() string
	Process(context.Context, string) (string, error)
	ProcessStream(context.Context, string) (<-chan string, error)
	Finished() bool
}
```

`ProcessStream` 返回的通道应在所有句段发送后关闭。Session 会逐段调用 `TTS.Synthesize`；如果底层 LLM 输出的是 token 流，可以先使用 `dialogue.Segment` 将 token 聚合成句段。

一个最小的规则对话引擎示例：

```go
type EchoDialogue struct{}

func (EchoDialogue) Opening() string { return "你好，我是语音助手。" }
func (EchoDialogue) Finished() bool  { return false }

func (EchoDialogue) Process(ctx context.Context, text string) (string, error) {
	return "你刚才说的是：" + text, nil
}

func (EchoDialogue) ProcessStream(ctx context.Context, text string) (<-chan string, error) {
	out := make(chan string, 1)
	go func() {
		defer close(out)
		select {
		case out <- "你刚才说的是：" + text + "。":
		case <-ctx.Done():
		}
	}()
	return out, nil
}
```

### LLM token 分段

`dialogue.Segment` 在遇到中英文标点或换行时输出一个句段，同时保留标点；输入关闭后会发送剩余文本。

```go
tokens := make(chan string, 2)
tokens <- "你好，请问"
tokens <- "有什么？"
close(tokens)

for sentence := range dialogue.Segment(ctx, tokens) {
	// sentence: "你好，"、"请问有什么？"
	_ = sentence
}
```

### TTS

```go
type TTSProvider interface {
	SynthesizeStream(context.Context, <-chan string, TTSConfig) (<-chan []byte, error)
	Synthesize(context.Context, string, TTSConfig) ([]byte, error)
	Cancel() error
}
```

Session 当前使用 `Synthesize` 逐句合成；`SynthesizeStream` 可供产品层或其他编排器使用。TTS 返回的音频应与 Transport 约定一致，通常为 PCM16 LE 单声道。

### 预热（可选）

Provider 可以额外实现：

```go
type Warmer interface {
	Warmup(context.Context) error
}
```

Session 启动时会调用 `Warmup`，失败只记录日志，不会阻止会话继续建立。

## 媒体状态机

### APP 场景

```text
Idle
  └─ EvAnswer ───────► BotSpeaking
                          │
                 EvBotDone│     EvBargeIn
                          ▼          │
                    WaitingUser ◄─ BargeIn
                       │  ▲            │
        EvSpeechStart │  │            │ EvBargeInDone
                       ▼  │            ▼
                  UserSpeaking     UserSpeaking
                       │
          EvSpeechEnd  ▼
                   Processing
                       │ EvProcessingDone
                       ▼
                   BotSpeaking
```

APP 默认表由 `mediafsm.AppTransitions()` 提供，适合已经建立连接的应用内语音会话。

### 电话场景

电话场景使用 `mediafsm.PhoneTransitions()`，会在开场前增加：

```text
Idle -> Dialing -> Ringing -> AMDDetecting -> BotSpeaking
```

其中 `EvAMDHuman` 进入机器人说话，`EvAMDMachine` 直接挂断。

### 自定义转换

也可以传入自定义 `[]mediafsm.Transition`：

```go
fsm := mediafsm.NewFSM(mediafsm.Idle, []mediafsm.Transition{
	{From: mediafsm.Idle, Event: mediafsm.EvAnswer, To: mediafsm.BotSpeaking},
	{From: mediafsm.BotSpeaking, Event: mediafsm.EvBotDone, To: mediafsm.WaitingUser},
})

fsm.OnTransition(func(from, to mediafsm.State, event mediafsm.Event) {
	log.Printf("%s --%s--> %s", from, event, to)
})
```

`mediafsm.New()` 默认使用 APP 转换表并关闭锁，仅适合单 goroutine；`NewFSM` 默认带 `sync.RWMutex`，适合跨 goroutine 调用。

## WebSocket 音频协议

`adapters/websocket` 将已经建立的 `*github.com/coder/websocket.Conn` 转换为 `session.Transport`。协议刻意保持简单：采样率和编码由连接建立时约定，不塞入每个音频帧。

| 方向 | 消息类型 | 内容 |
|------|----------|------|
| 客户端 → 服务端 | Binary | PCM16 LE、单声道音频帧，默认 8kHz |
| 客户端 → 服务端 | Text | `{"type":"interrupt"}`，通知应用中断当前播放 |
| 服务端 → 客户端 | Binary | TTS PCM 音频数据 |
| 服务端 → 客户端 | Text | `{"type":"interrupt"}`，服务端检测到 barge-in 后通知客户端停止播放 |

二进制帧建议使用 10/20/30ms 的 PCM 数据。8kHz、20ms 的单声道 PCM16 帧为 `320` 字节；16kHz、20ms 为 `640` 字节。连接关闭会关闭 `AudioIn()` 通道，Session 随之结束。

### WebSocket 服务端骨架

```go
import websocketadapter "github.com/mogenlee/VoiceAgent/adapters/websocket"

func serveVoice(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "session ended")

	transport := websocketadapter.New(conn)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	cfg := session.Config{
		SessionID: "ws-" + uuid.NewString(),
		ASR:       myASR,
		Dialogue:  myDialogue,
		TTS:       myTTS,
		// 其他 ASR/TTS/保护参数同上面的最小示例。
	}
	s := session.New(transport.SessionConfig(cfg))
	if err := s.FSM().Handle(mediafsm.EvAnswer); err != nil {
		return
	}

	transportErr := make(chan error, 1)
	go func() {
		transportErr <- transport.Run(ctx, nil)
		cancel() // 客户端断开时让 Session 结束
	}()

	result, sessionErr := s.Run(ctx)
	cancel()
	_ = <-transportErr // 连接关闭通常会返回 context.Canceled 或 close error

	log.Printf("session=%s err=%v events=%d", result.SessionID, sessionErr, len(result.Events))
}
```

实际 HTTP 路由、鉴权、房间成员管理和 LiveKit 音频发布仍由产品层负责。`Transport.PlayAudio` 应阻塞到当前音频播放完成或 `ctx` 被取消，以便 barge-in 能够及时停止播放。

## 音频和 VAD 示例

```go
// 8kHz、20ms、PCM16 单声道：160 个采样 = 320 字节。
frame := make([]byte, 320)

vad, err := pcm.NewVAD(8000, pcm.VADAggressive)
if err != nil {
	log.Fatal(err)
}
if !vad.ValidFrame(frame) {
	log.Fatal("invalid WebRTC VAD frame")
}

speech, err := vad.IsSpeech(frame)
energyDBFS := pcm.EnergyDBFS(frame)
fmt.Println("speech:", speech, "energy:", energyDBFS)
```

没有注入 `SpeechDetector` 时，Session 使用 `EnergyThresholdDBFS` 作为退回检测方案，默认值为 `-35 dBFS`。需要更严格的噪声过滤时，可以把 `*pcm.VAD` 直接赋给 `session.Config.SpeechDetector`。

常用 PCM 工具：

| 函数 | 用途 |
|------|------|
| `pcm.Resample8to16` / `Resample8to16Into` | 8kHz → 16kHz |
| `pcm.Resample16to8` | 16kHz → 8kHz |
| `pcm.EnergyDBFS` | 计算帧能量 |
| `pcm.FrameDuration` | 计算帧时长 |
| `pcm.PCM16ToFloat32` / `Float32ToPCM16` | PCM 与归一化采样互转 |
| `pcm.BuildWAVHeader` | 构造标准 44 字节 WAV 头 |

## 配置参考

### `session.Config`

| 字段 | 默认值 | 说明 |
|------|--------|------|
| `SessionID` | 无 | 会话唯一标识，会写入 `Result` 和日志 |
| `Transport` | 无 | 必填，音频输入输出实现 |
| `ASR` / `Dialogue` / `TTS` | 无 | Provider 和业务对话实现 |
| `ASRCfg` / `TTSCfg` | 零值 | 透传给 ASR/TTS 实现 |
| `LLMCfg` | 零值 | 由产品层 `DialogEngine` 自己使用，Session 不直接读取 |
| `Protection.MaxDurationSec` | `300` | 最大会话时长 |
| `Protection.MaxSilenceSec` | `15` | 用户说完后的最大静默时长 |
| `Protection.FirstSilenceTimeoutSec` | `6` | 开场后首次等待用户的超时 |
| `Transitions` | `AppTransitions()` | 媒体状态转换表 |
| `InputSampleRate` | `8000` | Transport 输入采样率 |
| `ASRSampleRate` | `16000` | ASR 输入采样率 |
| `SpeechDetector` | 能量检测 | 可注入 WebRTC VAD 或其他实现 |
| `EnergyThresholdDBFS` | `-35` | VAD 不可用时的能量阈值 |
| `FillerAudios` | 空 | LLM 处理期间播放的预合成填充词 PCM |
| `Metrics` | nil | 可选的延迟、错误和计数指标 |

### 填充词

填充词是已经由 TTS 生成的 PCM 数据。ASR 返回最终文本后，Session 会在等待对话引擎结果时轮流播放一段：

```go
cfg.FillerAudios = [][]byte{uhumPCM, pleaseWaitPCM}
```

填充词音频必须和 `Transport` 的播放格式一致；为空时不会播放。

## 错误、事件和 Metrics

Provider 可以返回结构化错误：

```go
err := aiface.NewTimeoutError("qwen_asr", "feed_audio", context.DeadlineExceeded)
if providerErr, ok := aiface.AsError(err); ok && providerErr.IsTimeout() {
	// 记录超时、降级或重试
}
```

编排层错误可以用 `apperr.Wrap` 保留阶段和是否可重试：

```go
return apperr.Wrap(apperr.StageTTS, "synthesize", true, err)
```

`Session.Run` 返回的 `Result` 包含会话 ID、持续时间和事件序列：

```go
result, err := s.Run(ctx)
for _, event := range result.Events {
	log.Printf("%s at %dms", event.EventType, event.TimestampMs)
}
```

事件类型覆盖用户说话起止、机器人说话起止、barge-in、静默超时、Provider 错误和挂断；当前 Session 主要记录实际发生的说话、打断、静默和挂断事件，Provider 错误事件类型保留给产品层扩展。接入 Prometheus、OpenTelemetry 等系统时，实现 `session.Metrics` 即可；不需要指标时保持 `Metrics == nil`。

## 构建与测试

```bash
# 全部测试
go test ./...

# 查看覆盖率
go test ./... -cover

# 竞态检测（建议在 CI 执行）
go test -race ./...

# 格式化和静态检查
go fmt ./...
go vet ./...
```

## 接入注意事项

1. **先驱动 FSM 再运行 Session**：APP 场景需要在 `Run` 前调用 `s.FSM().Handle(mediafsm.EvAnswer)`；电话场景按 `PhoneTransitions` 驱动拨号、振铃和 AMD 事件。
2. **保持帧格式一致**：Transport、VAD、ASR 和 TTS 的采样率、声道数、位深必须通过配置或协议约定统一。
3. **正确处理取消**：`PlayAudio`、Provider 流和 WebSocket 读写都应响应 `context.Context`，否则 barge-in 或客户端断开无法及时结束。
4. **不要跨 goroutine 使用无锁 FSM**：`mediafsm.New()` 使用 `Unsynced()`，仅适合单 goroutine；跨 goroutine 场景使用 `NewFSM` 默认锁实现。
5. **释放资源**：Provider 应响应 Session context 的取消并关闭 ASR 流；会话结束后由创建 Transport 的产品层调用 `Transport.Close()`，同时释放 Provider 自己持有的连接。

## 项目结构

模块名是 `github.com/mogenlee/VoiceAgent`，所有对外包均位于仓库根目录，可直接作为公共 SDK 导入：

```text
VoiceAgent/
├── session/                    会话编排器、Transport、事件和 Metrics
├── aiface/                     ASR / LLM / TTS / DialogEngine 接口
├── mediafsm/                   表驱动媒体状态机
├── dialogue/                   LLM token 按句切分工具
├── pcm/                        重采样、能量、VAD、PCM/WAV 工具
├── adapters/websocket/         WebSocket 音频协议适配器
├── apperr/                     编排层统一错误
├── go.mod
└── README.md
```

| 包 | 说明 |
|----|------|
| `session` | 会话编排器、Transport、事件和 Metrics |
| `aiface` | ASR / LLM / TTS / DialogEngine 接口 |
| `mediafsm` | 表驱动媒体状态机 |
| `dialogue` | LLM token 按句切分工具 |
| `pcm` | 重采样、能量、VAD、PCM/WAV 工具 |
| `adapters/websocket` | WebSocket 音频协议适配器 |
| `apperr` | 编排层统一错误 |

## 鸣谢

本项目在设计上深受以下开源项目的启发，在此致以诚挚的感谢：

### [Sonata](https://github.com/omeyang/Sonata)

[![License](https://img.shields.io/badge/License-AGPL--3.0-blue.svg)](https://github.com/omeyang/Sonata/blob/main/LICENSE)

Sonata 是一个基于 Go 的实时语音对话引擎，由 [omeyang](https://github.com/omeyang) 维护。本项目主要参考了 Sonata 的以下设计：

- **Provider 抽象**：ASR、LLM、TTS 各司其职、统一接口，便于替换和扩展。
- **Session 编排**：以 Session 为单元串联音频输入、ASR 流、对话引擎和 TTS 输出，生命周期清晰。
- **有限状态机（FSM）**：用表驱动状态机管理媒体交互流程，APP 和电话场景可复用同一套机制。

Sonata 的模块划分和接口设计为实时语音 Agent 的解耦提供了优秀范本，本项目在其基础上进一步将媒体传输层（Transport）从会话内核中分离，以适配 LiveKit、WebSocket、电话网关等多种音频通道。

感谢 omeyang 和 Sonata 社区对 Go 实时语音生态的贡献。

## 许可证

仓库当前未附带许可证文件；对外发布前请根据部署方式补充许可证和第三方依赖声明。
