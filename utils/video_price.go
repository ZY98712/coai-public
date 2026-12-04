package utils

import (
	"chat/globals"
	"strings"
)

// xAI prices Grok Imagine video per second by resolution (model pages,
// checked 2026-11-17; a real 6 s 720p 1.5-lite video cost $0.19):
//
//	grok-imagine-video-1.5-lite  480p $0.02  720p $0.03  1080p $0.14
//	grok-imagine-video           480p $0.05  720p $0.07  (no 1080p)
//	grok-imagine-video-1.5       480p $0.08  720p $0.14  1080p $0.25
//
// The admin sets one per-second price per model: its 720p price (the
// default). These factors scale it to the chosen resolution for the
// estimate and the hold; the final charge is xAI's reported cost.
var videoResolutionFactors = map[string]map[string]float32{
	"grok-imagine-video-1.5-lite": {"480p": 2.0 / 3, "720p": 1, "1080p": 14.0 / 3},
	"grok-imagine-video-1.5":      {"480p": 8.0 / 14, "720p": 1, "1080p": 25.0 / 14},
	"grok-imagine-video":          {"480p": 5.0 / 7, "720p": 1},
}

func videoFamily(model string) string {
	m := strings.ToLower(model)
	switch {
	case strings.Contains(m, "1.5-lite"):
		return "grok-imagine-video-1.5-lite"
	case strings.Contains(m, "1.5"):
		return "grok-imagine-video-1.5"
	default:
		return "grok-imagine-video"
	}
}

// VideoResolution returns the resolution a video will be made at: 720p by
// default, and at most 720p for the original grok-imagine-video.
func VideoResolution(model, resolution string) string {
	r := strings.ToLower(strings.TrimSpace(resolution))
	if _, ok := videoResolutionFactors[videoFamily(model)][r]; !ok {
		return "720p"
	}
	return r
}

// VideoResolutionFactor scales a model's 720p per-second price.
func VideoResolutionFactor(model, resolution string) float32 {
	return videoResolutionFactors[videoFamily(model)][VideoResolution(model, resolution)]
}

// EstimateVideoQuota is the points to hold for a video: seconds x the
// per-second (times-billing) price x the resolution factor.
func EstimateVideoQuota(model string, charge Charge, seconds int, resolution string) float32 {
	if charge == nil || !charge.IsBillingType(globals.TimesBilling) {
		return 0
	}
	return charge.GetOutput() * float32(VideoSeconds(&seconds)) * VideoResolutionFactor(model, resolution)
}
