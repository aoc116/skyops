package remote

import (
	"context"
	"errors"
)

var ErrRDPNotSupported = errors.New(
	"RDP provider is not implemented yet",
)

type RDPConfig struct {
	AssetID int64

	Host     string
	Port     int
	Username string
	Password []byte

	Width  int
	Height int
}

type RDPFrame struct {
	Width  int
	Height int
	Format string
	Data   []byte
}

type RDPStream interface {
	ReadFrame(ctx context.Context) (*RDPFrame, error)
	WriteInput(ctx context.Context, data []byte) error
	Resize(ctx context.Context, width, height int) error
	Close() error
}

type RDPProvider interface {
	Connect(
		ctx context.Context,
		config RDPConfig,
	) (RDPStream, error)
}

type UnsupportedRDPProvider struct{}

func (UnsupportedRDPProvider) Connect(
	ctx context.Context,
	config RDPConfig,
) (RDPStream, error) {
	return nil, ErrRDPNotSupported
}
