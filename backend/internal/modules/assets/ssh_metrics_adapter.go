package assets

import (
	"context"
	"errors"
	"time"
)

type SSHMetricsConnection interface {
	Exec(
		ctx context.Context,
		command string,
		timeout time.Duration,
	) (string, error)

	Close() error
}

type SSHMetricsDialer interface {
	OpenMetricsConnection(
		ctx context.Context,
		assetID int64,
		port int,
	) (SSHMetricsConnection, error)
}

type SSHMetricsRunnerAdapter struct {
	dialer SSHMetricsDialer
}

func NewSSHMetricsRunnerAdapter(dialer SSHMetricsDialer) *SSHMetricsRunnerAdapter {
	return &SSHMetricsRunnerAdapter{dialer: dialer}
}

func (a *SSHMetricsRunnerAdapter) ExecReadOnly(
	ctx context.Context,
	assetID int64,
	port int,
	command string,
	timeout time.Duration,
) (string, error) {
	if a == nil || a.dialer == nil {
		return "", ErrLinuxMetricsRunner
	}

	if assetID <= 0 || port < 1 || port > 65535 {
		return "", errors.New("invalid SSH connection parameters")
	}

	if command != LinuxMetricsCommand() {
		return "", errors.New("command is not an approved Linux metrics command")
	}

	if timeout <= 0 || timeout > 15*time.Second {
		return "", errors.New("invalid SSH execution timeout")
	}

	connection, err := a.dialer.OpenMetricsConnection(ctx, assetID, port)
	if err != nil {
		return "", err
	}
	defer connection.Close()

	execContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	done := make(chan struct{})
	defer close(done)

	go func() {
		select {
		case <-execContext.Done():
			_ = connection.Close()
		case <-done:
		}
	}()

	return connection.Exec(execContext, command, timeout)
}
