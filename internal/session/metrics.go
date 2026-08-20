package session

import "time"

// Metrics 是会话级别的度量收集接口。
// 实现方可对接 Prometheus、OpenTelemetry 或其他后端。
// 传入 nil 时所有调用静默跳过（零值安全）。
type Metrics interface {
	// RecordASRLatency 记录 ASR 识别延迟。
	RecordASRLatency(duration time.Duration)

	// RecordLLMFirstToken 记录 LLM 首 token 延迟。
	RecordLLMFirstToken(duration time.Duration)

	// RecordTTSFirstChunk 记录 TTS 首包延迟。
	RecordTTSFirstChunk(duration time.Duration)

	// RecordTurnLatency 记录完整轮次延迟（用户说完 -> 机器人开始回复）。
	RecordTurnLatency(duration time.Duration)

	// IncBargeIn 记录一次 barge-in 事件。
	IncBargeIn()

	// IncSilenceTimeout 记录一次静默超时事件。
	IncSilenceTimeout()

	// IncProviderError 记录一次提供者错误。
	IncProviderError(provider string)

	// SetCallActive 设置活跃通话数量（用于 gauge）。
	SetCallActive(count int)

	// IncFillerPlayed 记录一次填充词播放事件。
	IncFillerPlayed()

	// IncSpeculativeHit 记录一次预推理命中。
	IncSpeculativeHit()

	// IncSpeculativeMiss 记录一次预推理未命中。
	IncSpeculativeMiss()
}

// NopMetrics 是不执行任何操作的 Metrics 实现（默认值）。
type NopMetrics struct{}

func (NopMetrics) RecordASRLatency(time.Duration)        {}
func (NopMetrics) RecordLLMFirstToken(time.Duration)     {}
func (NopMetrics) RecordTTSFirstChunk(time.Duration)     {}
func (NopMetrics) RecordTurnLatency(time.Duration)       {}
func (NopMetrics) IncBargeIn()                            {}
func (NopMetrics) IncSilenceTimeout()                     {}
func (NopMetrics) IncProviderError(string)                {}
func (NopMetrics) SetCallActive(int)                      {}
func (NopMetrics) IncFillerPlayed()                       {}
func (NopMetrics) IncSpeculativeHit()                     {}
func (NopMetrics) IncSpeculativeMiss()                    {}