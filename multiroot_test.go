package jsonvector

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/koykov/vector"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type multirootStage struct {
	key string
	buf []byte
}

var (
	multiroots    [][]byte
	multirootsFmt [][]byte

	multirootStages    []multirootStage
	multirootStagesReg = map[string]int{}
)

func init() {
	_ = filepath.Walk("testdata/multiroot", func(path string, info os.FileInfo, err error) error {
		if filepath.Ext(path) == ".json" {
			b, _ := os.ReadFile(path)
			multiroots = append(multiroots, b)
			vec := NewVector()
			if err = vec.ParseCopy(b); err != nil {
				os.Exit(1)
			}
			var buf bytes.Buffer
			_ = vec.Beautify(&buf)
			multirootsFmt = append(multirootsFmt, buf.Bytes())
			return nil
		}
		return nil
	})
	for i := 10; i <= 100; i += 10 {
		key := strconv.Itoa(i)
		st := multirootStage{key: key}
		for j := 0; j < i; j++ {
			st.buf = append(st.buf, multiroots[j%len(multiroots)]...)
			if j > 0 {
				switch rand.Intn(5) {
				case 0:
					st.buf = append(st.buf, '\n')
				case 1:
					st.buf = append(st.buf, '\r')
				case 2:
					st.buf = append(st.buf, '\t')
				case 3:
					st.buf = append(st.buf, ' ')
				case 4:
					st.buf = append(st.buf, "\n\r\n\n\r\r\t\t   "...)
				}
			}
		}
		multirootStages = append(multirootStages, st)
		multirootStagesReg[key] = len(multirootStages) - 1
	}
}

func TestMultiroot(t *testing.T) {
	for i := 10; i <= 100; i += 10 {
		key := strconv.Itoa(i)
		t.Run(key, func(t *testing.T) {
			idx := multirootStagesReg[key]
			st := &multirootStages[idx]

			vec := Acquire()
			defer Release(vec)
			require.NoError(t, vec.ParseCopy(st.buf))

			vec.Each(func(idx int, root *vector.Node) {
				var buf bytes.Buffer
				_ = root.Beautify(&buf)

				origin := multirootsFmt[idx%len(multirootsFmt)]
				assert.Equal(t, origin, buf.Bytes(), "key %s root %d", key, idx)
			})
		})
	}
}

func TestMultirootBrokenTail(t *testing.T) {
	const count = 1000
	var buf bytes.Buffer
	for i := 0; i < count; i++ {
		buf.WriteString(fmt.Sprintf("{\"id\":%d}\n", i))
	}
	start := buf.Len()
	buf.WriteString(`{"id":`)

	vec := NewVector()
	err := vec.Parse(buf.Bytes())
	require.ErrorIs(t, err, vector.ErrUnexpEOF)
	assert.Equal(t, buf.Len(), vec.ErrorOffset())

	var me vector.MultirootError
	require.ErrorAs(t, err, &me)
	assert.Equal(t, count, me.RootIndex())
	assert.Equal(t, start, me.StartOffset())
	assert.Equal(t, buf.Len(), me.ErrorOffset())

	first, err := vec.RootByIndex(0).DotInt("id")
	require.NoError(t, err)
	assert.Equal(t, int64(0), first)

	last, err := vec.RootByIndex(count - 1).DotInt("id")
	require.NoError(t, err)
	assert.Equal(t, int64(count-1), last)
}

func BenchmarkMultiroot(b *testing.B) {
	for i := 10; i <= 100; i += 10 {
		key := strconv.Itoa(i)
		b.Run(key, func(b *testing.B) {
			idx := multirootStagesReg[key]
			st := &multirootStages[idx]

			vec := Acquire()
			defer Release(vec)
			b.ReportAllocs()
			b.SetBytes(int64(len(st.buf)))
			for j := 0; j < b.N; j++ {
				vec.Reset()
				if err := vec.Parse(st.buf); err != nil {
					b.Error(err)
				}
			}
		})
	}
}
