//go:build cgo && linux

package app

/*
#cgo LDFLAGS: -ldl
#include <dlfcn.h>
#include <stdlib.h>
#include <string.h>

typedef struct lame_global_struct lame_global_flags;
typedef lame_global_flags* (*lame_init_t)(void);
typedef int (*lame_set_int_t)(lame_global_flags*, int);
typedef int (*lame_init_params_t)(lame_global_flags*);
typedef int (*lame_encode_interleaved_t)(lame_global_flags*, const short int*, int, unsigned char*, int);
typedef int (*lame_encode_flush_t)(lame_global_flags*, unsigned char*, int);
typedef int (*lame_close_t)(lame_global_flags*);

static void* lame_handle = NULL;
static lame_init_t p_lame_init = NULL;
static lame_set_int_t p_lame_set_in_samplerate = NULL;
static lame_set_int_t p_lame_set_num_channels = NULL;
static lame_set_int_t p_lame_set_out_samplerate = NULL;
static lame_set_int_t p_lame_set_brate = NULL;
static lame_set_int_t p_lame_set_mode = NULL;
static lame_set_int_t p_lame_set_quality = NULL;
static lame_init_params_t p_lame_init_params = NULL;
static lame_encode_interleaved_t p_lame_encode_buffer_interleaved = NULL;
static lame_encode_flush_t p_lame_encode_flush = NULL;
static lame_close_t p_lame_close = NULL;

static int load_lame(void) {
    if (lame_handle != NULL) {
        return 0;
    }
    lame_handle = dlopen("libmp3lame.so.0", RTLD_LAZY);
    if (lame_handle == NULL) {
        lame_handle = dlopen("libmp3lame.so", RTLD_LAZY);
    }
    if (lame_handle == NULL) {
        return -1;
    }
    p_lame_init = (lame_init_t)dlsym(lame_handle, "lame_init");
    p_lame_set_in_samplerate = (lame_set_int_t)dlsym(lame_handle, "lame_set_in_samplerate");
    p_lame_set_num_channels = (lame_set_int_t)dlsym(lame_handle, "lame_set_num_channels");
    p_lame_set_out_samplerate = (lame_set_int_t)dlsym(lame_handle, "lame_set_out_samplerate");
    p_lame_set_brate = (lame_set_int_t)dlsym(lame_handle, "lame_set_brate");
    p_lame_set_mode = (lame_set_int_t)dlsym(lame_handle, "lame_set_mode");
    p_lame_set_quality = (lame_set_int_t)dlsym(lame_handle, "lame_set_quality");
    p_lame_init_params = (lame_init_params_t)dlsym(lame_handle, "lame_init_params");
    p_lame_encode_buffer_interleaved = (lame_encode_interleaved_t)dlsym(lame_handle, "lame_encode_buffer_interleaved");
    p_lame_encode_flush = (lame_encode_flush_t)dlsym(lame_handle, "lame_encode_flush");
    p_lame_close = (lame_close_t)dlsym(lame_handle, "lame_close");
    if (!p_lame_init || !p_lame_set_in_samplerate || !p_lame_set_num_channels ||
        !p_lame_set_out_samplerate || !p_lame_set_brate || !p_lame_set_mode ||
        !p_lame_set_quality || !p_lame_init_params || !p_lame_encode_buffer_interleaved ||
        !p_lame_encode_flush || !p_lame_close) {
        return -2;
    }
    return 0;
}

int lobe_lame_init_library(void) {
    return load_lame();
}

static int encode_lame(const short* pcm, int num_samples, int channels, int sample_rate,
                       int bitrate, unsigned char** out, int* out_len) {
    *out = NULL;
    *out_len = 0;
    int rc = load_lame();
    if (rc != 0) {
        return rc;
    }
    lame_global_flags* gfp = p_lame_init();
    if (gfp == NULL) {
        return -3;
    }
    p_lame_set_in_samplerate(gfp, sample_rate);
    p_lame_set_num_channels(gfp, channels);
    p_lame_set_out_samplerate(gfp, sample_rate);
    p_lame_set_brate(gfp, bitrate);
    p_lame_set_mode(gfp, channels == 1 ? 3 : 1);
    p_lame_set_quality(gfp, 5);
    if (p_lame_init_params(gfp) < 0) {
        p_lame_close(gfp);
        return -4;
    }
    int cap = (int)(num_samples * 1.25) + 7200 + 16384;
    if (cap < 16384) {
        cap = 16384;
    }
    unsigned char* buf = (unsigned char*)malloc((size_t)cap);
    if (buf == NULL) {
        p_lame_close(gfp);
        return -5;
    }
    int n = p_lame_encode_buffer_interleaved(gfp, pcm, num_samples, buf, cap);
    if (n < 0) {
        free(buf);
        p_lame_close(gfp);
        return -6;
    }
    int flush_cap = 7200 + 16384;
    unsigned char* fl = (unsigned char*)malloc((size_t)flush_cap);
    if (fl == NULL) {
        free(buf);
        p_lame_close(gfp);
        return -5;
    }
    int f = p_lame_encode_flush(gfp, fl, flush_cap);
    if (f < 0) {
        free(buf);
        free(fl);
        p_lame_close(gfp);
        return -7;
    }
    int total = n + f;
    unsigned char* result = (unsigned char*)malloc((size_t)(total > 0 ? total : 1));
    if (result == NULL) {
        free(buf);
        free(fl);
        p_lame_close(gfp);
        return -5;
    }
    if (n > 0) {
        memcpy(result, buf, (size_t)n);
    }
    if (f > 0) {
        memcpy(result + n, fl, (size_t)f);
    }
    free(buf);
    free(fl);
    p_lame_close(gfp);
    *out = result;
    *out_len = total;
    return 0;
}
*/
import "C"

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"unsafe"
)

var (
	googleMP3LoadOnce sync.Once
	googleMP3LoadErr  error
)

func ensureGoogleMP3Library() error {
	googleMP3LoadOnce.Do(func() {
		if rc := C.lobe_lame_init_library(); rc != 0 {
			googleMP3LoadErr = fmt.Errorf("MP3 encoding library unavailable (lame status %d)", int(rc))
		}
	})
	return googleMP3LoadErr
}

const googleMP3BitrateKBPS = 40

var googleMP3SampleRates = map[int]struct{}{
	8000: {}, 11025: {}, 12000: {}, 16000: {}, 22050: {},
	24000: {}, 32000: {}, 44100: {}, 48000: {},
}

func encodeGoogleMP3(pcm googlePcmAudio) ([]byte, error) {
	if err := ensureGoogleMP3Library(); err != nil {
		return nil, err
	}
	if pcm.bitsPerSample != 16 {
		return nil, fmt.Errorf("Cannot encode %d-bit PCM to MP3", pcm.bitsPerSample)
	}
	if pcm.channels < 1 || pcm.channels > 2 {
		return nil, fmt.Errorf("Cannot encode %d-channel audio to MP3", pcm.channels)
	}
	if _, ok := googleMP3SampleRates[pcm.sampleRate]; !ok {
		return nil, fmt.Errorf("Cannot encode %d Hz audio to MP3", pcm.sampleRate)
	}
	frameCount := len(pcm.data) / (2 * pcm.channels)
	if frameCount == 0 {
		return nil, errors.New("Cannot encode empty PCM to MP3")
	}
	samples := make([]int16, frameCount*pcm.channels)
	for i := 0; i < frameCount*pcm.channels; i++ {
		offset := i * 2
		samples[i] = int16(binary.LittleEndian.Uint16(pcm.data[offset : offset+2]))
	}
	var out *C.uchar
	var outLen C.int
	rc := C.encode_lame(
		(*C.short)(unsafe.Pointer(&samples[0])),
		C.int(frameCount),
		C.int(pcm.channels),
		C.int(pcm.sampleRate),
		C.int(googleMP3BitrateKBPS),
		&out,
		&outLen,
	)
	if rc != 0 {
		return nil, fmt.Errorf("MP3 encoding failed (lame status %d)", int(rc))
	}
	if out == nil || outLen <= 0 {
		return nil, errors.New("MP3 encoding returned no audio")
	}
	defer C.free(unsafe.Pointer(out))
	return C.GoBytes(unsafe.Pointer(out), outLen), nil
}
