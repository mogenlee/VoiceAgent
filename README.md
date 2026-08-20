# LiveKit Voice Agent

Go 实时语音 Agent 编排骨架，借鉴 Sonata 的 Provider + Session + FSM 设计。

```text
LiveKit room audio -> ASR -> Dialogue/LLM -> TTS -> LiveKit audio track
```

媒体传输由 LiveKit 负责，会话编排不绑定具体 ASR、LLM、TTS 厂商。
