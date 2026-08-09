package updater

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	ErrUnavailable = errors.New("网页更新器未配置")
	ErrInProgress  = errors.New("项目更新正在进行中")
)

type State string

const (
	StateUnavailable State = "unavailable"
	StateIdle        State = "idle"
	StateQueued      State = "queued"
	StateRunning     State = "running"
	StateSucceeded   State = "succeeded"
	StateFailed      State = "failed"
)

type Status struct {
	Available       bool       `json:"available"`
	State           State      `json:"state"`
	RequestedAt     *time.Time `json:"requestedAt"`
	StartedAt       *time.Time `json:"startedAt"`
	CompletedAt     *time.Time `json:"completedAt"`
	CurrentRevision string     `json:"currentRevision"`
	TargetRevision  string     `json:"targetRevision"`
	Message         string     `json:"message"`
}

type Service struct {
	directory string
	now       func() time.Time
	mu        sync.Mutex
}

func NewService(directory string) *Service {
	return &Service{directory: strings.TrimSpace(directory), now: time.Now}
}

func (s *Service) Status() Status {
	if s == nil || s.directory == "" {
		return Status{State: StateUnavailable, Message: ErrUnavailable.Error()}
	}
	info, err := os.Stat(s.directory)
	if err != nil || !info.IsDir() {
		return Status{State: StateUnavailable, Message: ErrUnavailable.Error()}
	}
	status, err := readStatus(filepath.Join(s.directory, "status"))
	if errors.Is(err, os.ErrNotExist) {
		return Status{Available: true, State: StateIdle}
	}
	if err != nil {
		return Status{Available: true, State: StateFailed, Message: "读取更新状态失败"}
	}
	status.Available = true
	if !validState(status.State) {
		status.State = StateFailed
		status.Message = "更新器返回了无效状态"
	}
	return status
}

func (s *Service) Request(ctx context.Context) (Status, error) {
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	current := s.Status()
	if !current.Available {
		return current, ErrUnavailable
	}
	if current.State == StateQueued || current.State == StateRunning {
		return current, ErrInProgress
	}

	requestedAt := s.now().UTC()
	queued := Status{Available: true, State: StateQueued, RequestedAt: &requestedAt, Message: "更新请求已提交"}
	if err := writeStatus(filepath.Join(s.directory, "status"), queued); err != nil {
		return Status{}, fmt.Errorf("写入更新状态: %w", err)
	}
	requestPath := filepath.Join(s.directory, "request")
	request, err := os.OpenFile(requestPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return s.Status(), ErrInProgress
	}
	if err != nil {
		failedAt := s.now().UTC()
		_ = writeStatus(filepath.Join(s.directory, "status"), Status{Available: true, State: StateFailed, RequestedAt: &requestedAt, CompletedAt: &failedAt, Message: "创建更新请求失败"})
		return Status{}, fmt.Errorf("创建更新请求: %w", err)
	}
	_, writeErr := fmt.Fprintf(request, "requestedAt=%s\n", requestedAt.Format(time.RFC3339Nano))
	closeErr := request.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(requestPath)
		failedAt := s.now().UTC()
		_ = writeStatus(filepath.Join(s.directory, "status"), Status{Available: true, State: StateFailed, RequestedAt: &requestedAt, CompletedAt: &failedAt, Message: "写入更新请求失败"})
		if writeErr != nil {
			return Status{}, fmt.Errorf("写入更新请求: %w", writeErr)
		}
		return Status{}, fmt.Errorf("关闭更新请求: %w", closeErr)
	}
	return queued, nil
}

func readStatus(path string) (Status, error) {
	file, err := os.Open(path)
	if err != nil {
		return Status{}, err
	}
	defer file.Close()

	values := make(map[string]string)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		values[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	if err := scanner.Err(); err != nil {
		return Status{}, err
	}
	return Status{
		State:           State(values["state"]),
		RequestedAt:     parseTime(values["requestedAt"]),
		StartedAt:       parseTime(values["startedAt"]),
		CompletedAt:     parseTime(values["completedAt"]),
		CurrentRevision: truncate(values["currentRevision"], 128),
		TargetRevision:  truncate(values["targetRevision"], 128),
		Message:         truncate(values["message"], 512),
	}, nil
}

func writeStatus(path string, status Status) error {
	directory := filepath.Dir(path)
	temporary, err := os.CreateTemp(directory, ".status-*")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return err
	}
	values := []struct{ key, value string }{
		{"state", string(status.State)},
		{"requestedAt", formatTime(status.RequestedAt)},
		{"startedAt", formatTime(status.StartedAt)},
		{"completedAt", formatTime(status.CompletedAt)},
		{"currentRevision", status.CurrentRevision},
		{"targetRevision", status.TargetRevision},
		{"message", strings.ReplaceAll(strings.ReplaceAll(status.Message, "\r", " "), "\n", " ")},
	}
	for _, value := range values {
		if _, err := fmt.Fprintf(temporary, "%s=%s\n", value.key, value.value); err != nil {
			temporary.Close()
			return err
		}
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryPath, path)
}

func parseTime(value string) *time.Time {
	if value == "" {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return nil
	}
	parsed = parsed.UTC()
	return &parsed
}

func formatTime(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func validState(value State) bool {
	switch value {
	case StateIdle, StateQueued, StateRunning, StateSucceeded, StateFailed:
		return true
	default:
		return false
	}
}

func truncate(value string, limit int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit])
}
