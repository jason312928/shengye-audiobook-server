// Package media contains the FFmpeg/FFprobe primitives shared by the HTTP,
// synthesis and assembly layers. Domain workflows remain in their own
// packages; only process invocation and response decoding live here.
package media

import (
	"encoding/json"
	"os/exec"
	"strconv"
)

// Duration returns the container duration in seconds using ffprobe.
func Duration(path string) (float64, error) {
	out, err := exec.Command("ffprobe", "-v", "quiet", "-print_format", "json", "-show_format", path).Output()
	if err != nil {
		return 0, err
	}
	var result struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		return 0, err
	}
	return strconv.ParseFloat(result.Format.Duration, 64)
}
