package guacd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	ErrProtocolInvalid = errors.New("invalid guacamole protocol instruction")
	ErrInstructionSize = errors.New("guacamole instruction exceeds limit")
)

const (
	MaxInstructionBytes = 16 << 20
	MaxElementBytes     = 8 << 20
	MaxElements         = 128
)

type Instruction struct {
	Elements []string
}

func EncodeInstruction(elements ...string) ([]byte, error) {
	if len(elements) == 0 || len(elements) > MaxElements {
		return nil, ErrProtocolInvalid
	}

	var builder strings.Builder

	for i, element := range elements {
		if !utf8.ValidString(element) {
			return nil, ErrProtocolInvalid
		}

		if len(element) > MaxElementBytes {
			return nil, ErrInstructionSize
		}

		if i > 0 {
			builder.WriteByte(',')
		}

		builder.WriteString(strconv.Itoa(len(element)))
		builder.WriteByte('.')
		builder.WriteString(element)
	}

	builder.WriteByte(';')

	if builder.Len() > MaxInstructionBytes {
		return nil, ErrInstructionSize
	}

	return []byte(builder.String()), nil
}

func DecodeInstruction(raw []byte) (Instruction, error) {
	if len(raw) == 0 || len(raw) > MaxInstructionBytes {
		return Instruction{}, ErrProtocolInvalid
	}

	if raw[len(raw)-1] != ';' {
		return Instruction{}, ErrProtocolInvalid
	}

	content := string(raw[:len(raw)-1])

	elements := make([]string, 0, 8)

	for len(content) > 0 {
		dot := strings.IndexByte(content, '.')

		if dot <= 0 {
			return Instruction{}, ErrProtocolInvalid
		}

		lengthText := content[:dot]

		if len(lengthText) > 9 {
			return Instruction{}, ErrInstructionSize
		}

		length, err := strconv.Atoi(lengthText)
		if err != nil || length < 0 || length > MaxElementBytes {
			return Instruction{}, ErrProtocolInvalid
		}

		content = content[dot+1:]

		if len(content) < length {
			return Instruction{}, io.ErrUnexpectedEOF
		}

		element := content[:length]

		if !utf8.ValidString(element) {
			return Instruction{}, ErrProtocolInvalid
		}

		elements = append(elements, element)

		if len(elements) > MaxElements {
			return Instruction{}, ErrInstructionSize
		}

		content = content[length:]

		if len(content) == 0 {
			break
		}

		if content[0] != ',' {
			return Instruction{}, ErrProtocolInvalid
		}

		content = content[1:]

		if len(content) == 0 {
			return Instruction{}, ErrProtocolInvalid
		}
	}

	if len(elements) == 0 {
		return Instruction{}, ErrProtocolInvalid
	}

	return Instruction{
		Elements: elements,
	}, nil
}

func ReadInstruction(
	reader *bufio.Reader,
) (Instruction, []byte, error) {
	if reader == nil {
		return Instruction{}, nil, ErrProtocolInvalid
	}

	var raw []byte

	for {
		b, err := reader.ReadByte()
		if err != nil {
			return Instruction{}, nil, err
		}

		raw = append(raw, b)

		if len(raw) > MaxInstructionBytes {
			return Instruction{}, nil, ErrInstructionSize
		}

		if b == ';' {
			break
		}
	}

	instruction, err := DecodeInstruction(raw)
	if err != nil {
		return Instruction{}, raw, err
	}

	return instruction, raw, nil
}

func WriteInstruction(
	writer io.Writer,
	elements ...string,
) error {
	if writer == nil {
		return ErrProtocolInvalid
	}

	data, err := EncodeInstruction(elements...)
	if err != nil {
		return err
	}

	written, err := writer.Write(data)
	if err != nil {
		return err
	}

	if written != len(data) {
		return fmt.Errorf("short guacamole instruction write")
	}

	return nil
}
