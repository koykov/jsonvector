package jsonvector

import (
	"bytes"
	"errors"

	"github.com/koykov/bytealg"
	"github.com/koykov/vector"
)

var (
	// Byte constants.
	bNull  = []byte("null")
	bTrue  = []byte("true")
	bFalse = []byte("false")

	errBadInit = errors.New("bad vector initialization, use jsonvector.NewVector() or jsonvector.Acquire()")
)

// Main internal parser helper.
func (vec *Vector) parse(s []byte, copy bool) (err error) {
	if !vec.CheckBit(vector.FlagInit) {
		err = errBadInit
		return
	}

	s = bytealg.TrimBytesFmt4(s)
	if err = vec.SetSrc(s, copy); err != nil {
		return
	}

	var (
		offset int
		eof    bool
	)
	for offset < len(s) {
		if offset, eof = skipfmt(s, offset); eof {
			break
		}

		start := offset

		// Acquire root node.
		root, i := vec.AcquireNode(0)

		// Parse source data.
		if offset, err = vec.parseGeneric(0, offset, root); err != nil {
			vec.SetErrOffset(offset)
			if vec.RootLen() > 1 {
				return vector.NewMultirootError(vec.RootLen()-1, start, offset, err)
			}
			return err
		}
		// Update root node in vector.
		vec.ReleaseNode(i, root)
	}

	// Check unparsed tail.
	if offset < vec.SrcLen() {
		vec.SetErrOffset(offset)
		return vector.ErrUnparsedTail
	}

	return
}

// Generic parser helper.
func (vec *Vector) parseGeneric(depth, offset int, node *vector.Node) (int, error) {
	var err error
	node.SetOffset(vec.Index.Len(depth))
	src := vec.Src()
	srcp := vec.SrcAddr()
	n := len(src)
	_ = src[n-1]
	switch {
	case src[offset] == 'n':
		// Check null node.
		if len(src[offset:]) > 3 && bytes.Equal(bNull, src[offset:offset+4]) {
			node.SetType(vector.TypeNull)
			offset += 4
		} else {
			return offset, vector.ErrUnexpId
		}
	case src[offset] == '{':
		// Check open object node.
		node.SetType(vector.TypeObject)
		offset, err = vec.parseObject(depth+1, offset, node)
	case src[offset] == '[':
		// Check open array node.
		node.SetType(vector.TypeArray)
		offset, err = vec.parseArray(depth+1, offset, node)
	case src[offset] == '"':
		// Check string node.
		node.SetType(vector.TypeString)
		// Save offset of string value.
		node.Value().SetAddr(srcp, n).SetOffset(offset + 1)
		// Get index of end of string value.
		e := vector.IndexByteAtNE(src, '"', offset+1)
		if e < 0 {
			return n, vector.ErrUnexpEOS
		}
		node.Value().SetBit(flagEscape, true) // Always mark string as escaped to avoid double indexing.
		node.Value().SetLen(e - offset - 1)
		offset = e + 1
	case isDigit(src[offset]):
		// Check number node.
		if offset < n {
			// Get the edges of number.
			i := offset
			for isDigitDot(src[i]) {
				i++
				if i == n {
					break
				}
			}
			node.SetType(vector.TypeNumber)
			node.Value().InitRaw(srcp, offset, i-offset)
			offset = i
		} else {
			vec.SetErrOffset(offset)
			return offset, vector.ErrUnexpEOF
		}
	case src[offset] == 't':
		// Check bool (true) node.
		if len(src[offset:]) > 3 && bytes.Equal(bTrue, src[offset:offset+4]) {
			node.SetType(vector.TypeBool)
			node.Value().InitRaw(srcp, offset, 4)
			offset += 4
		} else {
			return offset, vector.ErrUnexpId
		}
	case src[offset] == 'f':
		// Check bool (false) node.
		if len(src[offset:]) > 4 && bytes.Equal(bFalse, src[offset:offset+5]) {
			node.SetType(vector.TypeBool)
			node.Value().InitRaw(srcp, offset, 5)
			offset += 5
		} else {
			return offset, vector.ErrUnexpId
		}
	default:
		err = vector.ErrUnexpId
	}
	return offset, err
}

// Object parsing helper.
func (vec *Vector) parseObject(depth, offset int, node *vector.Node) (int, error) {
	node.SetOffset(vec.Index.Len(depth))
	offset++
	var (
		err error
		eof bool
	)
	src := vec.Src()
	n := len(src)
	_ = src[n-1]
	for offset < n {
		if src[offset] == '}' {
			// Edge case: empty object.
			offset++
			return offset, nil
		}
		if offset, eof = skipfmt(src, offset); eof {
			return offset, vector.ErrUnexpEOF
		}
		if src[offset] == '}' {
			// Edge case: empty object.
			offset++
			return offset, nil
		}
		// Parse key.
		if src[offset] != '"' {
			// Key should be a string wrapped with double quotas.
			return offset, vector.ErrUnexpId
		}
		offset++
		// Acquire new node.
		child, i := vec.AcquireChildWithType(node, depth, vector.TypeUnknown)
		// Fill up key's offset and length.
		child.Key().TakeAddr(src).SetOffset(offset)
		e := vec.parseKey(src, offset)
		if e < 0 {
			return n, vector.ErrUnexpEOS
		}
		child.Key().SetLen(e - offset)
		child.Key().SetBit(flagEscape, true)
		offset = e + 1
		if offset == n {
			return offset, vector.ErrUnexpEOF
		}
		if offset, eof = skipfmt(src, offset); eof {
			return offset, vector.ErrUnexpEOF
		}
		// Check division symbol.
		if src[offset] == ':' {
			offset++
		} else {
			return offset, vector.ErrUnexpId
		}
		if offset == n {
			return offset, vector.ErrUnexpEOF
		}
		if offset, eof = skipfmt(src, offset); eof {
			return offset, vector.ErrUnexpEOF
		}
		// Parse value.
		// Value may be an arbitrary type.
		if offset, err = vec.parseGeneric(depth, offset, child); err != nil {
			return offset, err
		}
		// Return updated node to the vector.
		vec.ReleaseNode(i, child)
		if offset == n {
			return offset, vector.ErrUnexpEOF
		}
		if offset, eof = skipfmt(src, offset); eof {
			return offset, vector.ErrUnexpEOF
		}
		if src[offset] == '}' {
			// End of the object caught.
			offset++
			return offset, nil
		}
		if src[offset] == ',' {
			// Object elements separator caught.
			offset++
		} else {
			return offset, vector.ErrUnexpId
		}
		if offset == n {
			return offset, vector.ErrUnexpEOF
		}
		if offset, eof = skipfmt(src, offset); eof {
			return offset, vector.ErrUnexpEOF
		}
	}
	return offset, vector.ErrUnexpEOF
}

// Array parsing helper.
func (vec *Vector) parseArray(depth, offset int, node *vector.Node) (int, error) {
	node.SetOffset(vec.Index.Len(depth))
	offset++
	var (
		err error
		eof bool
	)
	src := vec.Src()
	n := len(src)
	_ = src[n-1]
	for offset < n {
		if src[offset] == ']' {
			// Edge case: empty array.
			offset++
			return offset, nil
		}
		if offset, eof = skipfmt(src, offset); eof {
			return offset, vector.ErrUnexpEOF
		}
		if src[offset] == ']' {
			// Edge case: empty array.
			offset++
			return offset, nil
		}
		// Acquire new node.
		child, i := vec.AcquireChildWithType(node, depth, vector.TypeUnknown)
		// Parse the value.
		if offset, err = vec.parseGeneric(depth, offset, child); err != nil {
			return offset, err
		}
		// Return updated node to the vector.
		vec.ReleaseNode(i, child)
		if offset == n {
			return offset, vector.ErrUnexpEOF
		}
		if offset, eof = skipfmt(src, offset); eof {
			return offset, vector.ErrUnexpEOF
		}
		if src[offset] == ']' {
			// End of the array caught.
			offset++
			return offset, nil
		}
		if src[offset] == ',' {
			// Array elements separator caught.
			offset++
		} else {
			return offset, vector.ErrUnexpId
		}
		if offset == n {
			return offset, vector.ErrUnexpEOF
		}
		if offset, eof = skipfmt(src, offset); eof {
			return offset, vector.ErrUnexpEOF
		}
	}
	return offset, vector.ErrUnexpEOF
}

func (vec *Vector) parseKey(src []byte, offset int) int {
	n := len(src)
	_ = src[n-1]
	mn := imin(n, offset+8)
	for i := offset; i < mn; i++ {
		if src[i] == '"' {
			return i
		}
		if src[i] == '\\' {
			break
		}
	}
	return vector.IndexByteAtNE(src, '"', offset)
}

func imin(a, b int) (r int) {
	if r = a; r > b {
		r = b
	}
	return
}
