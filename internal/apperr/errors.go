package apperr

import "fmt"

// Stage 表示错误发生的会话阶段。
type Stage string

const (
	StageSession   Stage = "session"
	StageASR       Stage = "asr"
	StageLLM       Stage = "llm"
	StageTTS       Stage = "tts"
	StageTransport Stage = "transport"
)

// Error 是编排层统一错误，保留阶段、操作、可重试属性和底层原因。
type Error struct {
	Stage     Stage
	Operation string
	Retryable bool
	Err       error
}

// Error 返回包含阶段和操作的可读错误信息。
func (e *Error) Error() string { return fmt.Sprintf("%s %s: %v", e.Stage, e.Operation, e.Err) }

// Unwrap 返回底层错误，支持 errors.Is 和 errors.As。
func (e *Error) Unwrap() error { return e.Err }

// Wrap 将底层错误包装为统一编排错误。
func Wrap(stage Stage, operation string, retryable bool, err error) error {
	if err == nil {
		return nil
	}
	return &Error{Stage: stage, Operation: operation, Retryable: retryable, Err: err}
}
