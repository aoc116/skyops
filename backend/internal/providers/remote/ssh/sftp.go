package ssh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote"
	"github.com/pkg/sftp"
)

var (
	ErrInvalidSFTPPath = errors.New("invalid SFTP path")
	ErrSFTPPathEscape  = errors.New("SFTP path traversal rejected")
)

type sftpClient struct {
	client *sftp.Client
}

func newSFTPClient(client *sftp.Client) *sftpClient {
	return &sftpClient{
		client: client,
	}
}

func normalizeSFTPPath(value string) (string, error) {
	if value == "" || len(value) > 4096 {
		return "", ErrInvalidSFTPPath
	}

	if strings.ContainsRune(value, '\x00') ||
		strings.Contains(value, "\\") ||
		strings.ContainsAny(value, "\r\n") {
		return "", ErrInvalidSFTPPath
	}

	for _, segment := range strings.Split(value, "/") {
		if segment == ".." {
			return "", ErrSFTPPathEscape
		}
	}

	cleaned := path.Clean(value)

	if cleaned == "." {
		cleaned = "/"
	}

	if !path.IsAbs(cleaned) {
		cleaned = "/" + cleaned
	}

	if cleaned != "/" {
		cleaned = strings.TrimSuffix(cleaned, "/")
	}

	return cleaned, nil
}

func (c *sftpClient) List(
	ctx context.Context,
	directory string,
) ([]remote.SFTPEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	cleaned, err := normalizeSFTPPath(directory)
	if err != nil {
		return nil, err
	}

	realPath, err := c.client.RealPath(cleaned)
	if err != nil {
		return nil, fmt.Errorf("resolve SFTP directory: %w", err)
	}

	if _, err := normalizeSFTPPath(realPath); err != nil {
		return nil, err
	}
	if err := enforceSFTPJail(realPath); err != nil {
		return nil, err
	}

	entries, err := c.client.ReadDir(realPath)
	if err != nil {
		return nil, fmt.Errorf("list SFTP directory: %w", err)
	}

	result := make([]remote.SFTPEntry, 0, len(entries))

	for _, entry := range entries {
		entryPath := path.Join(realPath, entry.Name())

		if _, err := normalizeSFTPPath(entryPath); err != nil {
			continue
		}

		result = append(result, remote.SFTPEntry{
			Name:    entry.Name(),
			Path:    entryPath,
			Size:    entry.Size(),
			IsDir:   entry.IsDir(),
			Mode:    entry.Mode().String(),
			ModTime: entry.ModTime(),
		})
	}

	return result, nil
}

func (c *sftpClient) Stat(
	ctx context.Context,
	value string,
) (*remote.SFTPEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	cleaned, err := normalizeSFTPPath(value)
	if err != nil {
		return nil, err
	}

	realPath, err := c.client.RealPath(cleaned)
	if err != nil {
		return nil, fmt.Errorf("resolve SFTP path: %w", err)
	}
	if err := enforceSFTPJail(realPath); err != nil {
		return nil, err
	}

	info, err := c.client.Stat(realPath)
	if err != nil {
		return nil, fmt.Errorf("stat SFTP path: %w", err)
	}

	return &remote.SFTPEntry{
		Name:    info.Name(),
		Path:    realPath,
		Size:    info.Size(),
		IsDir:   info.IsDir(),
		Mode:    info.Mode().String(),
		ModTime: info.ModTime(),
	}, nil
}

func (c *sftpClient) Mkdir(
	ctx context.Context,
	value string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	cleaned, err := normalizeSFTPPath(value)
	if err != nil {
		return err
	}

	if cleaned == "/" {
		return ErrInvalidSFTPPath
	}

	parent := path.Dir(cleaned)

	realParent, err := c.client.RealPath(parent)
	if err != nil {
		return fmt.Errorf("resolve SFTP parent directory: %w", err)
	}

	target := path.Join(realParent, path.Base(cleaned))

	return c.client.Mkdir(target)
}

func (c *sftpClient) Rename(
	ctx context.Context,
	oldPath string,
	newPath string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	oldClean, err := normalizeSFTPPath(oldPath)
	if err != nil {
		return err
	}

	newClean, err := normalizeSFTPPath(newPath)
	if err != nil {
		return err
	}

	oldReal, err := c.client.RealPath(oldClean)
	if err != nil {
		return fmt.Errorf("resolve source path: %w", err)
	}

	newParent, err := c.client.RealPath(path.Dir(newClean))
	if err != nil {
		return fmt.Errorf("resolve destination parent: %w", err)
	}

	newReal := path.Join(newParent, path.Base(newClean))

	if oldReal == "/" || newReal == "/" {
		return ErrInvalidSFTPPath
	}

	info, err := c.client.Stat(oldReal)
	if err != nil {
		return err
	}

	if info.IsDir() &&
		(newReal == oldReal ||
			strings.HasPrefix(newReal, oldReal+"/")) {
		return ErrSFTPPathEscape
	}

	return c.client.Rename(oldReal, newReal)
}

func (c *sftpClient) Remove(
	ctx context.Context,
	value string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	cleaned, err := normalizeSFTPPath(value)
	if err != nil {
		return err
	}

	if cleaned == "/" {
		return ErrInvalidSFTPPath
	}

	realPath, err := c.client.RealPath(cleaned)
	if err != nil {
		return fmt.Errorf("resolve SFTP path: %w", err)
	}

	if realPath == "/" {
		return ErrInvalidSFTPPath
	}

	info, err := c.client.Stat(realPath)
	if err != nil {
		return err
	}

	if info.IsDir() {
		return errors.New("directory removal is not supported")
	}

	return c.client.Remove(realPath)
}

func (c *sftpClient) Open(
	ctx context.Context,
	value string,
) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	cleaned, err := normalizeSFTPPath(value)
	if err != nil {
		return nil, err
	}

	realPath, err := c.client.RealPath(cleaned)
	if err != nil {
		return nil, fmt.Errorf("resolve SFTP file: %w", err)
	}
	if err := enforceSFTPJail(realPath); err != nil {
		return nil, err
	}

	info, err := c.client.Stat(realPath)
	if err != nil {
		return nil, err
	}

	if info.IsDir() {
		return nil, errors.New("cannot open a directory")
	}

	file, err := c.client.Open(realPath)
	if err != nil {
		return nil, fmt.Errorf("open SFTP file: %w", err)
	}

	return file, nil
}

func (c *sftpClient) Create(
	ctx context.Context,
	value string,
) (io.WriteCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	cleaned, err := normalizeSFTPPath(value)
	if err != nil {
		return nil, err
	}

	if cleaned == "/" {
		return nil, ErrInvalidSFTPPath
	}

	parent := path.Dir(cleaned)

	realParent, err := c.client.RealPath(parent)
	if err != nil {
		return nil, fmt.Errorf("resolve SFTP parent: %w", err)
	}

	target := path.Join(realParent, path.Base(cleaned))
	if err := enforceSFTPJail(target); err != nil {
		return nil, err
	}

	file, err := c.client.Create(target)
	if err != nil {
		return nil, fmt.Errorf("create SFTP file: %w", err)
	}

	return file, nil
}

func enforceSFTPJail(resolved string) error {
	jail := strings.TrimSpace(os.Getenv("SFTP_ROOT_JAIL"))
	if jail == "" {
		return nil
	}
	cleanedJail, err := normalizeSFTPPath(jail)
	if err != nil {
		return err
	}
	cleaned, err := normalizeSFTPPath(resolved)
	if err != nil {
		return err
	}
	if cleaned == cleanedJail || strings.HasPrefix(cleaned, cleanedJail+"/") {
		return nil
	}
	return ErrSFTPPathEscape
}

func (c *sftpClient) Close() error {
	if c.client == nil {
		return nil
	}

	return c.client.Close()
}
