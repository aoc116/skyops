package guacd

import (
	"bufio"
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	remoteprovider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote"
)

func TestEncodeDecodeInstruction(t *testing.T) {
	input := []string{
		"select",
		"rdp",
		"测试服务器",
	}

	encoded, err := EncodeInstruction(input...)
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := DecodeInstruction(encoded)
	if err != nil {
		t.Fatal(err)
	}

	if len(decoded.Elements) != len(input) {
		t.Fatalf(
			"expected %d elements, got %d",
			len(input),
			len(decoded.Elements),
		)
	}

	for i := range input {
		if decoded.Elements[i] != input[i] {
			t.Fatalf(
				"element %d mismatch: expected %q, got %q",
				i,
				input[i],
				decoded.Elements[i],
			)
		}
	}
}

func TestDecodeInvalidInstruction(t *testing.T) {
	tests := [][]byte{
		[]byte("abc;"),
		[]byte("5.select;"),
		[]byte("1.a,;"),
		[]byte("2.a;"),
		[]byte("1.a"),
	}

	for _, input := range tests {
		if _, err := DecodeInstruction(input); err == nil {
			t.Fatalf("expected invalid instruction: %q", input)
		}
	}
}

func TestEncodeUnicodeByteLength(t *testing.T) {
	encoded, err := EncodeInstruction("测试")
	if err != nil {
		t.Fatal(err)
	}

	expected := "6.测试;"
	if string(encoded) != expected {
		t.Fatalf("expected %q, got %q", expected, encoded)
	}
}

func TestReadMultipleInstructions(t *testing.T) {
	raw := "6.select,3.rdp;4.size,3.800,3.600,2.96;"

	reader := bufio.NewReader(
		strings.NewReader(raw),
	)

	first, _, err := ReadInstruction(reader)
	if err != nil {
		t.Fatal(err)
	}

	second, _, err := ReadInstruction(reader)
	if err != nil {
		t.Fatal(err)
	}

	if first.Elements[0] != "select" {
		t.Fatalf("unexpected first instruction: %#v", first)
	}

	if second.Elements[0] != "size" {
		t.Fatalf("unexpected second instruction: %#v", second)
	}
}

func TestClientInstructionWhitelist(t *testing.T) {
	allowed, err := EncodeInstruction(
		"key",
		"1",
		"1",
	)

	if err != nil {
		t.Fatal(err)
	}

	if err := validateClientInstructions(allowed); err != nil {
		t.Fatalf("valid instruction rejected: %v", err)
	}

	forbidden, err := EncodeInstruction(
		"select",
		"rdp",
	)

	if err != nil {
		t.Fatal(err)
	}

	if err := validateClientInstructions(forbidden); err == nil {
		t.Fatal("select instruction must not be accepted from browser input")
	}
}

func TestGuacdHandshakeMock(t *testing.T) {
	server, client := net.Pipe()

	defer client.Close()

	finished := make(chan error, 1)

	go func() {
		defer server.Close()

		reader := bufio.NewReader(server)

		selectInstruction, _, err := ReadInstruction(reader)
		if err != nil {
			finished <- err
			return
		}

		if selectInstruction.Elements[0] != "select" {
			finished <- ErrGuacdHandshake
			return
		}

		if err := WriteInstruction(
			server,
			"args",
			"hostname",
			"port",
			"username",
			"password",
			"ignore-cert",
		); err != nil {
			finished <- err
			return
		}

		expected := []string{
			"size",
			"audio",
			"video",
			"image",
			"timezone",
			"connect",
		}

		for _, opcode := range expected {
			instruction, _, err := ReadInstruction(reader)
			if err != nil {
				finished <- err
				return
			}

			if instruction.Elements[0] != opcode {
				finished <- ErrGuacdHandshake
				return
			}
		}

		if err := WriteInstruction(
			server,
			"ready",
			"mock-session",
		); err != nil {
			finished <- err
			return
		}

		finished <- nil
	}()

	c := NewClient()
	c.handshakeTimeout = 3 * time.Second

	stream, err := c.handshake(
		context.Background(),
		client,
		remoteprovider.RDPConfig{
			AssetID:  1,
			Host:     "192.0.2.10",
			Port:     3389,
			Username: "Administrator",
			Password: []byte("not-a-real-password"),
			Width:    1280,
			Height:   720,
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if stream == nil {
		t.Fatal("expected RDP stream")
	}

	if err := <-finished; err != nil {
		t.Fatal(err)
	}

	_ = stream.Close()
}

func TestGuacdFrameTunnel(t *testing.T) {
	server, client := net.Pipe()

	defer server.Close()

	stream := &Stream{
		conn:   client,
		reader: bufio.NewReader(client),
	}

	expected, err := EncodeInstruction(
		"sync",
		"12345",
	)
	if err != nil {
		t.Fatal(err)
	}

	go func() {
		_, _ = server.Write(expected)
	}()

	frame, err := stream.ReadFrame(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if frame.Format != "guac" {
		t.Fatalf("unexpected format: %s", frame.Format)
	}

	if string(frame.Data) != string(expected) {
		t.Fatalf("unexpected frame data: %q", frame.Data)
	}

	input, err := EncodeInstruction(
		"key",
		"1",
		"1",
	)
	if err != nil {
		t.Fatal(err)
	}

	readResult := make(chan []byte, 1)

	go func() {
		buf := make([]byte, len(input))
		_, _ = io.ReadFull(server, buf)
		readResult <- buf
	}()

	if err := stream.WriteInput(
		context.Background(),
		input,
	); err != nil {
		t.Fatal(err)
	}

	received := <-readResult

	if string(received) != string(input) {
		t.Fatalf("unexpected tunnel input: %q", received)
	}

	_ = stream.Close()
}

func TestLocalEndpointOnly(t *testing.T) {
	client := NewClient()

	invalid := &models.RelayNode{
		Address:      "192.168.1.20",
		Port:         4822,
		ProtocolMode: models.RelayProtocolGUCLocal,
		Status:       1,
	}

	if err := validateRelayEndpoint(invalid); err == nil {
		t.Fatal("remote guacd_local endpoint must be rejected")
	}

	valid := &models.RelayNode{
		Address:      "127.0.0.1",
		Port:         4822,
		ProtocolMode: models.RelayProtocolGUCLocal,
		Status:       1,
	}

	if err := validateRelayEndpoint(valid); err != nil {
		t.Fatalf("loopback endpoint rejected: %v", err)
	}

	_ = client
}

func TestRDPConfigValidation(t *testing.T) {
	valid := remoteprovider.RDPConfig{
		AssetID:  1,
		Host:     "192.0.2.10",
		Port:     3389,
		Username: "Administrator",
		Password: []byte("secret"),
		Width:    1920,
		Height:   1080,
	}

	if err := validateRDPConfig(valid); err != nil {
		t.Fatal(err)
	}

	invalid := valid
	invalid.Width = 100

	if err := validateRDPConfig(invalid); err == nil {
		t.Fatal("invalid screen width must be rejected")
	}

	invalid = valid
	invalid.Port = 70000

	if err := validateRDPConfig(invalid); err == nil {
		t.Fatal("invalid RDP port must be rejected")
	}
}
