package main

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"sync"
	"time"

	"github.com/ebitengine/oto/v3"
)

const soundRate = 24000 // that of the offline voices

var (
	soundOnce sync.Once
	sound     *oto.Context
	soundErr  error
)

// playing is one piece of speech.
type playing struct {
	mu   sync.Mutex
	p    *oto.Player
	end  bool
	held bool
}

type pcmReader struct{ b []byte }

func (r *pcmReader) Read(b []byte) (int, error) {
	if len(r.b) == 0 {
		return 0, io.EOF
	}
	n := copy(b, r.b)
	r.b = r.b[n:]
	return n, nil
}

func playPCM(s []int16) (*playing, error) {
	soundOnce.Do(func() {
		var ready chan struct{}
		sound, ready, soundErr = oto.NewContext(&oto.NewContextOptions{SampleRate: soundRate, ChannelCount: 1, Format: oto.FormatSignedInt16LE, BufferSize: 60 * time.Millisecond})
		if soundErr == nil {
			<-ready
		}
	})
	if soundErr != nil {
		return nil, errors.New("the sound could not be started: " + soundErr.Error())
	}
	b := make([]byte, 2*len(s))
	for i, v := range s {
		binary.LittleEndian.PutUint16(b[2*i:], uint16(v))
	}
	p := &playing{p: sound.NewPlayer(&pcmReader{b})}
	p.p.Play()
	return p, nil
}

func (p *playing) set(f func()) { p.mu.Lock(); defer p.mu.Unlock(); f() }
func (p *playing) pause()       { p.set(func() { p.held = true; p.p.Pause() }) }
func (p *playing) resume()      { p.set(func() { p.held = false; p.p.Play() }) }
func (p *playing) stop()        { p.set(func() { p.end = true; p.p.Pause() }) }

// wait returns when the piece has been heard or stopped.
func (p *playing) wait() {
	for {
		time.Sleep(20 * time.Millisecond)
		over := false
		p.set(func() { over = p.end || !p.held && !p.p.IsPlaying() })
		if over {
			return
		}
	}
}

// readWAV gives the sound of a WAV file as one channel at the app's own rate.
func readWAV(b []byte) ([]int16, error) {
	bad := errors.New("this sound could not be read")
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, bad
	}
	ch, rate, bits := 0, 0, 0
	for p := 12; p+8 <= len(b); {
		n := int(binary.LittleEndian.Uint32(b[p+4:]))
		d := b[p+8:]
		d = d[:min(max(n, 0), len(d))]
		switch string(b[p : p+4]) {
		case "fmt ":
			if len(d) < 16 {
				return nil, bad
			}
			ch, rate, bits = int(binary.LittleEndian.Uint16(d[2:])), int(binary.LittleEndian.Uint32(d[4:])), int(binary.LittleEndian.Uint16(d[14:]))
		case "data":
			if ch < 1 || rate < 1 || bits != 16 {
				return nil, bad
			}
			in := make([]int16, len(d)/2/ch)
			for i := range in {
				in[i] = int16(binary.LittleEndian.Uint16(d[2*ch*i:]))
			}
			return resample(in, rate, soundRate), nil
		}
		p += 8 + n + n&1
		if n < 0 {
			break
		}
	}
	return nil, bad
}

func resample(in []int16, from, to int) []int16 {
	if from == to || len(in) < 2 {
		return in
	}
	out := make([]int16, len(in)*to/from)
	for i := range out {
		x := float64(i) * float64(from) / float64(to)
		k := min(int(x), len(in)-2)
		f := x - float64(k)
		out[i] = int16(float64(in[k])*(1-f) + float64(in[k+1])*f)
	}
	return out
}

// stretch makes speech faster or slower and keeps its pitch: it takes short
// overlapping windows and shifts each one to where it fits the last one best.
func stretch(in []int16, rate float32) []int16 {
	const win, hop, seek = 960, 480, 240 // 40, 20 and 10 ms
	if rate > 0.99 && rate < 1.01 || len(in) < 4*win {
		return in
	}
	var w [win]float64
	for i := range w {
		w[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/win)
	}
	out := make([]float64, int(float64(len(in))/float64(rate))+2*win)
	prev, n := 0, 0
	for k := 0; ; k++ {
		at := int(float64(k*hop) * float64(rate))
		if at+win+seek >= len(in) || k*hop+win >= len(out) {
			break
		}
		if k > 0 {
			next, best, top := prev+hop, at, math.Inf(-1)
			for s := max(0, at-seek); s <= at+seek; s += 4 {
				if next+hop > len(in) || s+hop > len(in) {
					break
				}
				var c, e float64
				for i := 0; i < hop; i += 4 {
					a, b := float64(in[next+i]), float64(in[s+i])
					c += a * b
					e += b * b
				}
				if c /= math.Sqrt(e + 1); c > top {
					best, top = s, c
				}
			}
			at = best
		}
		for i := range win {
			g := w[i]
			if k == 0 && i < hop {
				g = 1
			}
			out[k*hop+i] += float64(in[at+i]) * g
		}
		prev, n = at, k*hop+win
	}
	r := make([]int16, n)
	for i := range r {
		r[i] = int16(max(-32768, min(32767, out[i])))
	}
	return r
}
