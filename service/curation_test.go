package service

import "testing"

func TestIsExcluded(t *testing.T) {
	excludedIDs := []string{"akrck02", "akrck02.github.io", "memories", "learning-python", "os-configurations"}
	for _, id := range excludedIDs {
		if !isExcluded(id) {
			t.Errorf("isExcluded(%q) = false, want true", id)
		}
	}

	kept := []string{"valhalla", "gtd", "papiro", "whisper", "image-compressor"}
	for _, id := range kept {
		if isExcluded(id) {
			t.Errorf("isExcluded(%q) = true, want false", id)
		}
	}
}
