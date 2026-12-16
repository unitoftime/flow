package audio

import (
	"math"
	"sync/atomic"
	"time"

	"github.com/unitoftime/beep"
	"github.com/unitoftime/beep/effects"
	"github.com/unitoftime/beep/speaker"
)

// type Settings struct {
// 	Loop bool
// 	// Playback mode: once, loop, despawn (entity once source completes), remove (remove audio components once sound completes
// 	// Volume float64
// 	// Speed float64
// 	// Paused bool
// }

type Channel struct {
	mixer  *beep.Mixer
	ctrl   *beep.Ctrl
	volume *effects.Volume

	playOnlyGen atomic.Uint64 // Bumped by every PlayOnly, so that only the newest one plays, see PlayOnly
}

func NewChannel() *Channel {
	mixer := &beep.Mixer{}
	ctrl := &beep.Ctrl{
		Streamer: mixer,
		Paused:   false,
	}
	volume := &effects.Volume{
		Streamer: ctrl,
		Base:     2,
		Volume:   0,
		Silent:   false,
	}
	return &Channel{
		mixer:  mixer,
		ctrl:   ctrl,
		volume: volume,
	}
}
func (c *Channel) Add(channels ...*Channel) {
	if c == nil {
		return
	}

	for _, channel := range channels {
		if channel == nil {
			return
		}

		// TODO: Prevent the same channel from being added multiple times?

		c.add(channel.volume)
	}
}

// Get the number of sources currently playing
func (c *Channel) NumSources() int {
	if c == nil {
		return 0
	}
	speaker.Lock()
	length := c.mixer.Len()
	speaker.Unlock()
	return length
}

func (c *Channel) add(streamer beep.Streamer) {
	if streamer == nil {
		return
	}

	speaker.Lock()
	c.mixer.Add(streamer)
	speaker.Unlock()
}

func (c *Channel) PlayOnly(src *Source, loop bool) {
	if c == nil {
		return
	}
	if src == nil {
		return
	}

	gen := c.playOnlyGen.Add(1)
	go func() {
		streamer, err := src.Streamer()
		if err != nil {
			return
		} // TODO: Snuffed error message

		var playing beep.Streamer = streamer
		if loop {
			// Note: -1 indicates to loop forever
			playing = beep.Loop(-1, streamer)
		}

		// Note: Checked, cleared and added under one lock, so that when calls overlap only the newest one is left playing
		speaker.Lock()
		defer speaker.Unlock()
		if c.playOnlyGen.Load() != gen {
			return
		}
		c.mixer.Clear()
		c.mixer.Add(playing)
	}()
}

// func (c *Channel) PlayStreamer(streamer beep.Streamer) {
// 	if c == nil { return }
// 	go func() {
// 		c.add(streamer)
// 	}()
// }

func (c *Channel) Play(src *Source) {
	if c == nil {
		return
	}
	if src == nil {
		return
	}

	// TODO: You need to pass these via a channel/queue to execute on some other thread. The speaker locks for miliseconds at a time
	go func() {
		streamer, err := src.Streamer()
		if err != nil {
			return
		} // TODO: Snuffed error message
		c.add(streamer)
	}()
}

// Play the source with the requested volume
// Volume: 0 == Mute
// Volume: 1 == Normal Volume
func (c *Channel) Play2(src *Source, volume float64) {
	c.PlayPitched(src, volume, 1)
}

// Play the source with the requested volume, resampled by pitch.
// Note: Pitch and speed move together, so the sound also gets shorter as the
// pitch rises. For short sounds (voice blips) the length change is inaudible.
// Pitch: 1 == Unmodified
// Pitch: 2 == One octave up (and twice as fast)
// Pitch: 0.5 == One octave down (and half as fast)
func (c *Channel) PlayPitched(src *Source, volume, pitch float64) {
	c.PlayCounted(src, volume, pitch, nil)
}

// Same as PlayPitched, and also keeps count of the copies playing in playing: it goes up
// when the sound is started and back down when it finishes. That lets a caller limit how
// many copies of one sound overlap. playing can be nil
func (c *Channel) PlayCounted(src *Source, volume, pitch float64, playing *atomic.Int32) {
	if c == nil {
		return
	}
	if src == nil {
		return
	}

	if volume <= 0 {
		return
	}
	if pitch <= 0 {
		pitch = 1
	}

	// Note: Counted up right away rather than in the goroutine, so a sound started on the same frame already sees it
	if playing != nil {
		playing.Add(1)
	}

	// TODO: You need to pass these via a channel/queue to execute on some other thread. The speaker locks for miliseconds at a time
	go func() {
		streamer, err := src.Streamer()
		if err != nil {
			if playing != nil {
				playing.Add(-1)
			}
			return
		} // TODO: Snuffed error message

		var pitched beep.Streamer = streamer
		if pitch != 1 {
			// Note: Quality 3 is the recommended range for on-the-fly resampling
			pitched = beep.ResampleRatio(3, pitch, streamer)
		}
		if playing != nil {
			pitched = beep.Seq(pitched, beep.Callback(func() { playing.Add(-1) }))
		}

		// The effect applies Base^Volume, so convert the caller's linear gain
		// into that domain. Passing it through raw would make 1.15 play at
		// 1.4x and 1.4 at 2.5x, which clips a normalized sample.
		volStreamer := effects.Volume{
			Streamer: pitched,
			Base: 10,
			Volume: math.Log10(volume),
			Silent: false,
		}
		c.add(&volStreamer)
	}()
}

// Converts a number of semitones into a pitch value for PlayPitched.
// Semitones(0) == 1 (unmodified), Semitones(12) == 2 (one octave up)
func Semitones(n float64) float64 {
	return math.Pow(2, n/12)
}

// func (c *Channel) Paused() bool {
// 	if c == nil { return false }
// 	return c.ctrl.Paused
// }

// func (c *Channel) Pause() {
// 	if c == nil { return }

// 	speaker.Lock()
// 	c.ctrl.Paused = true
// 	speaker.Unlock()
// }

// func (c *Channel) Unpause() {
// 	if c == nil { return }

// 	speaker.Lock()
// 	c.ctrl.Paused = false
// 	speaker.Unlock()
// }

func (c *Channel) SetMute(val bool) {
	if c == nil {
		return
	}
	speaker.Lock()
	c.volume.Silent = val
	speaker.Unlock()
}

func (c *Channel) SetVolume(val float64) {
	if c == nil {
		return
	}
	speaker.Lock()
	c.volume.Volume = val
	speaker.Unlock()
}

func (c *Channel) Mute() {
	if c == nil {
		return
	}
	speaker.Lock()
	c.volume.Silent = true
	speaker.Unlock()
}
func (c *Channel) Unmute() {
	if c == nil {
		return
	}
	speaker.Lock()
	c.volume.Silent = false
	speaker.Unlock()
}
func (c *Channel) Muted() bool {
	if c == nil {
		return false
	}
	return c.volume.Silent
}

func (c *Channel) AddVolume(val float64) {
	if c == nil {
		return
	}
	speaker.Lock()
	c.volume.Volume += val
	speaker.Unlock()
}
func (c *Channel) Volume() float64 {
	if c == nil {
		return 0
	}
	return c.volume.Volume
}

// fmpeg -i input.mp3 -c:a libvorbis -q:a 0 -b:a 44100 output.ogg
var defaultSampleRate = beep.SampleRate(44100)
var MasterChannel *Channel

func Initialize() error {
	err := speaker.Init(defaultSampleRate,
		4*defaultSampleRate.N(time.Second/60)) // Buffer length of 4 * (1/60) of a second
	if err != nil {
		return err
	}

	MasterChannel = NewChannel()
	speaker.Play(MasterChannel.volume)
	return nil
}
