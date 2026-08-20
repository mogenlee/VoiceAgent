// Package websocket 将 WebSocket 音频协议适配为编排引擎的 Transport 接口。
package websocket

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/coder/websocket"
	"github.com/mogenlee/VoiceAgent/session"
)

// Adapter 是一个双向 WebSocket 音频适配器，同时实现 session.AudioInput 和 session.Transport。
type Adapter struct {
	conn    *websocket.Conn
	frames  chan []byte
	writeMu sync.Mutex
}

// New 使用已经建立的 WebSocket 连接创建适配器。
func New(conn *websocket.Conn) *Adapter {
	return &Adapter{conn: conn, frames: make(chan []byte, 32)}
}

// AudioIn 返回客户端上传的二进制 PCM 音频帧。
func (a *Adapter) AudioIn() <-chan []byte {
	return a.frames
}

// PlayAudio 将一帧 PCM 音频以二进制消息写回客户端。
func (a *Adapter) PlayAudio(ctx context.Context, audio []byte) error {
	return a.PublishPCM(ctx, audio)
}

// PublishPCM 将一帧 PCM 音频以二进制消息写回客户端。
func (a *Adapter) PublishPCM(ctx context.Context, frame []byte) error {
	a.writeMu.Lock()
	defer a.writeMu.Unlock()
	return a.conn.Write(ctx, websocket.MessageBinary, frame)
}

// StopPlayback 通知客户端停止当前播放内容。
func (a *Adapter) StopPlayback(ctx context.Context) error {
	return a.writeJSON(ctx, map[string]string{"type": "interrupt"})
}

// Close 关闭 WebSocket 连接。
func (a *Adapter) Close() error {
	return a.conn.Close(websocket.StatusNormalClosure, "session ended")
}

// Run 读取客户端消息，转发 PCM 帧和控制事件，连接结束时关闭输入通道。
func (a *Adapter) Run(ctx context.Context, interrupt func(context.Context) error) error {
	defer close(a.frames)
	for {
		kind, data, err := a.conn.Read(ctx)
		if err != nil {
			return err
		}
		switch kind {
		case websocket.MessageBinary:
			select {
			case a.frames <- data:
			case <-ctx.Done():
				return ctx.Err()
			}
		case websocket.MessageText:
			var msg struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(data, &msg); err != nil {
				return fmt.Errorf("解析 WebSocket 控制消息: %w", err)
			}
			if msg.Type == "interrupt" && interrupt != nil {
				if err := interrupt(ctx); err != nil {
					return err
				}
			}
		}
	}
}

// SessionConfig 返回将适配器注入语音会话所需的配置。
func (a *Adapter) SessionConfig(cfg session.Config) session.Config {
	cfg.Transport = a
	return cfg
}

func (a *Adapter) writeJSON(ctx context.Context, value any) error {
	a.writeMu.Lock()
	defer a.writeMu.Unlock()
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return a.conn.Write(ctx, websocket.MessageText, data)
}

var _ session.Transport = (*Adapter)(nil)
