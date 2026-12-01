package ringtone

import (
	"bytes"
	"errors"
	"fmt"
	"time"

	"github.com/egoist/mygo/audio"
	// MP3 for the user's ringtone files: the package registers its decoder with mygo/audio (WAV is built in). Pure Go.
	_ "github.com/egoist/mygo/audio/mp3"
)

// Limits of a user's ringtone file. The duration cap is about memory: MyGo keeps a decoded sound as 48 kHz-class
// stereo float32 (about 23 MB per minute), and the sound stays resident for as long as it is the chosen ringtone.
const (
	// MaxCustomBytes is the largest encoded file DecodeCustom looks at.
	MaxCustomBytes = 20 << 20
	// MaxCustomDuration is the longest decoded sound DecodeCustom accepts.
	MaxCustomDuration = 60 * time.Second
)

var (
	// ErrTooLarge: the file is bigger than MaxCustomBytes or the sound is longer than MaxCustomDuration.
	ErrTooLarge = errors.New("ringtone: the file is too large or the sound too long")
	// ErrUnsupported: the file is empty, not in a format the app decodes, damaged, or a sound of no length.
	ErrUnsupported = errors.New("ringtone: the file is not a supported sound")
)

// sound is a decoded sound that can hand out looping players (real: mygoSound; tests: fakes). It never opens the
// output device by itself: only Play on a player does.
type sound interface {
	newLoopingPlayer() (player, error)
	duration() time.Duration
}

type mygoSound struct{ s *audio.Sound }

func (m mygoSound) newLoopingPlayer() (player, error) {
	p := m.s.NewPlayer()
	p.SetLoop(true)
	return p, nil
}

func (m mygoSound) duration() time.Duration { return m.s.Duration() }

// Decoded is a ringtone decoded into memory, ready to play. It is immutable and safe to share between goroutines;
// creating one makes no sound and does not open the audio device.
type Decoded struct{ snd sound }

// Duration is the length of one pass of the sound.
func (d *Decoded) Duration() time.Duration {
	if d == nil || d.snd == nil {
		return 0
	}
	return d.snd.duration()
}

// boundedDecoder makes ReadSound stop with ErrTooLarge once more than max frames were decoded, so a file whose
// header does not state its length (a streamed WAV) cannot allocate without bound, and caps the reservation
// ReadSound makes from a header's claimed length.
type boundedDecoder struct {
	audio.Decoder
	max, got, reserve int64
}

func (b *boundedDecoder) Len() int64 {
	n := b.Decoder.Len()
	if n > b.reserve {
		return b.reserve
	}
	return n
}

func (b *boundedDecoder) Read(buf []float32) (int, error) {
	n, err := b.Decoder.Read(buf)
	if ch := b.Channels(); ch > 0 {
		b.got += int64(n / ch)
	}
	if b.got > b.max {
		return 0, ErrTooLarge
	}
	return n, err
}

// DecodeCustom checks and decodes a user's audio file in any format registered with MyGo's audio package (WAV and MP3; the
// format is recognised by content, not by the file name).
// Errors wrap ErrTooLarge or ErrUnsupported (errors.Is works). A file over MaxCustomBytes is refused unread; a sound
// longer than MaxCustomDuration is refused from the header when the format states its length, and otherwise while
// decoding, as soon as the limit is passed. Hostile input never panics: a panic inside a decoder is recovered and
// reported as ErrUnsupported.
func DecodeCustom(data []byte) (d *Decoded, err error) {
	defer func() {
		if r := recover(); r != nil {
			d, err = nil, fmt.Errorf("%w: decoder failure", ErrUnsupported)
		}
	}()
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: empty file", ErrUnsupported)
	}
	if len(data) > MaxCustomBytes {
		return nil, fmt.Errorf("%w: %d bytes (limit %d)", ErrTooLarge, len(data), MaxCustomBytes)
	}
	dec, _, err := audio.NewDecoder(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	rate := int64(dec.SampleRate())
	if rate <= 0 || dec.Channels() < 1 {
		return nil, fmt.Errorf("%w: no sample rate or channels", ErrUnsupported)
	}
	maxFrames := int64(MaxCustomDuration/time.Second) * rate
	if n := dec.Len(); n > maxFrames {
		return nil, fmt.Errorf("%w: the sound is longer than %v", ErrTooLarge, MaxCustomDuration)
	}
	// An uncompressed frame is at least one byte of the file, so the file size in frames is all a WAV can hold; a
	// compressed sound just grows past the reservation. A lying header cannot inflate it.
	snd, err := audio.ReadSound(&boundedDecoder{Decoder: dec, max: maxFrames, reserve: int64(len(data))})
	if err != nil {
		if errors.Is(err, ErrTooLarge) {
			return nil, fmt.Errorf("%w: the sound is longer than %v", ErrTooLarge, MaxCustomDuration)
		}
		return nil, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	if snd.Duration() <= 0 {
		return nil, fmt.Errorf("%w: the sound has no length", ErrUnsupported)
	}
	if snd.Duration() > MaxCustomDuration {
		return nil, fmt.Errorf("%w: the sound is longer than %v", ErrTooLarge, MaxCustomDuration)
	}
	return &Decoded{snd: mygoSound{s: snd}}, nil
}
