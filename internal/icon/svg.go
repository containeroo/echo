package icon

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	// MaxSVGBytes bounds the size of SVG files.
	MaxSVGBytes = 256 * 1024
	// svgNamespace identifies SVG documents.
	svgNamespace = "http://www.w3.org/2000/svg"
	// maxSVGElements bounds the number of elements in an SVG.
	maxSVGElements = 512
	// maxSVGDepth bounds XML nesting in an SVG.
	maxSVGDepth = 24
)

// ValidateSVG checks document structure without sanitizing artwork; callers must isolate its delivery.
func ValidateSVG(data []byte) ([]byte, error) {
	if len(data) == 0 || len(data) > MaxSVGBytes {
		return nil, errors.New("SVG must be at most 256 KiB")
	}

	if err := validateSVGDocument(data); err != nil {
		return nil, err
	}

	return data, nil
}

// svgState tracks the root, nesting depth and element budget of one XML document.
type svgState struct {
	// depth counts currently open elements.
	depth int
	// count counts all encountered start elements, including the root.
	count int
}

// validateSVGDocument decodes the XML and requires one complete SVG root.
func validateSVGDocument(data []byte) error {
	// Strip the UTF-8 BOM before decoding so the XML declaration can be the first token.
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var state svgState
	for {
		first := decoder.InputOffset() == 0
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("invalid SVG XML: %w", err)
		}
		if err := state.consume(token, first); err != nil {
			return err
		}
	}

	if state.count == 0 || state.depth != 0 {
		return errors.New("SVG requires one complete root")
	}
	return nil
}

// consume enforces document-level XML token restrictions without modifying artwork.
func (s *svgState) consume(token xml.Token, first bool) error {
	switch t := token.(type) {
	case xml.StartElement:
		return s.start(t.Name)
	case xml.EndElement:
		s.depth--
	case xml.CharData:
		if s.depth == 0 && strings.TrimSpace(string(t)) != "" {
			return errors.New("unexpected text outside SVG root")
		}
	case xml.Directive:
		return errors.New("SVG directives are not allowed")
	case xml.ProcInst:
		if !first || t.Target != "xml" {
			return errors.New("SVG processing instructions are not allowed")
		}
	}
	return nil
}

// start checks root identity and updates the document's structural limits.
func (s *svgState) start(name xml.Name) error {
	if s.depth == 0 && !validSVGRoot(s.count, name) {
		return errors.New("SVG requires one root in the SVG namespace")
	}

	s.depth++
	s.count++

	if s.depth > maxSVGDepth || s.count > maxSVGElements {
		return errors.New("SVG is too complex")
	}
	return nil
}

// validSVGRoot requires the first and only top-level element to be SVG.
func validSVGRoot(count int, name xml.Name) bool {
	return count == 0 &&
		name.Local == "svg" &&
		name.Space == svgNamespace
}
