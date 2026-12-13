package picturetext

// Range is a stretch of the video, in milliseconds, with text at the bottom.
type Range struct{ FromMs, ToMs int64 }

// Ranges turns per-frame results (frame i is at i*stepMs, and stands for the
// stepMs around it) into ranges. A single missing frame between two text
// frames is bridged; a range of a single frame is dropped.
func Ranges(text []bool, stepMs int64) []Range {
	var out []Range
	n := len(text)
	for i := 0; i < n; i++ {
		if !text[i] {
			continue
		}
		j := i
		for j+1 < n && (text[j+1] || j+2 < n && text[j+2]) {
			j++
		}
		if !text[j] {
			j--
		}
		if j > i {
			from := int64(i)*stepMs - stepMs/2
			if from < 0 {
				from = 0
			}
			out = append(out, Range{from, int64(j)*stepMs + stepMs/2})
		}
		i = j
	}
	return out
}
