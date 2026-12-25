package production

import (
	"slices"
	"strings"
)

// DemuxFailed reports an ffmpeg that said its input failed (Android extension). An unexplained hardware exit can be
// retried in software, but changing encoder cannot repair the input.
func DemuxFailed(lines []string) bool {
	return slices.ContainsFunc(lines, func(line string) bool {
		return strings.HasPrefix(line, "[in#") && strings.Contains(line, "] [error] Error during demuxing")
	})
}
