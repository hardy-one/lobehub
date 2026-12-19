//go:build !cgo || !linux

package app

import "errors"

func encodeGoogleMP3(pcm googlePcmAudio) ([]byte, error) {
	return nil, errors.New("MP3 encoding requires libmp3lame support (cgo build)")
}
