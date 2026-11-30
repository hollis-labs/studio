package media

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Pre-call estimates.
//
// Neither suite has a dry run: design_generate, design_edit and the audio tools compute their
// own estimate only when the job is submitted (they return estimated_cost_usd with the job id).
// So the module estimates before calling, from the tables below. They mirror the suites'
// estimate() code (shared-services, design-suite/src/design_suite/providers/*.py and
// audio-suite/src/audio_suite/{gen,elevenlabs}.py at 4d344fe), with one change: where a suite
// falls back to a mid price for a model or style it does not know, the module uses the top
// of that provider's table, so an unknown choice is over- rather than under-estimated.
//
// One live source is used where the suite offers it: for provider openrouter the module asks
// design_models (a free read) for the model's estimate_usd, which is the suite's own pre-submit
// figure (the mean of recent logged calls for that model, else a default). If that read fails
// the table below is used.
//
// Every figure is an estimate and is labelled so; the ledger replaces it with the cost the
// suite reports once the job is done.

// unknownPerUnit is charged for a provider the module has no table for: high on purpose.
const unknownPerUnit = 0.25

// OpenAI image prices per image (quality, size): gpt-image-1 table, as openai_api.PRICE.
var openaiImage = map[[2]string]float64{
	{"low", "1024x1024"}: 0.011, {"low", "1024x1536"}: 0.016, {"low", "1536x1024"}: 0.016,
	{"medium", "1024x1024"}: 0.042, {"medium", "1024x1536"}: 0.063, {"medium", "1536x1024"}: 0.063,
	{"high", "1024x1024"}: 0.167, {"high", "1024x1536"}: 0.25, {"high", "1536x1024"}: 0.25,
}

// Google image prices per image by model, as google_api.PRICE; the unknown fallback is the Pro price.
var googleImage = map[string]float64{"gemini-2.5-flash-image": 0.039, "gemini-3-pro-image-preview": 0.134}

const googleImageDefault = "gemini-2.5-flash-image"

// Retro Diffusion per image by style family, as retro_diffusion.PRICE; default style rd_plus.
var retroImage = map[string]float64{"rd_fast": 0.03, "rd_plus": 0.06, "rd_mini": 0.06, "rd_pro": 0.18}

// OpenRouter defaults per image when design_models cannot be read, as openrouter.model_estimate.
const (
	openrouterDefaultModel = "google/gemini-3.1-flash-image"
	openrouterRaster       = 0.06
	openrouterVector       = 0.08
)

// Audio: ElevenLabs rough dollars per unit (elevenlabs.EST), Lyria per clip (gen.MUSIC_MODELS).
const (
	elevenTTSPerChar  = 0.00018
	elevenSFXPerCall  = 0.02
	elevenMusicPerMin = 0.50
	geminiTTSPer1k    = 0.01
	openaiTTSPerMin   = 0.015
	openaiCharsPerMin = 900.0
)

var lyriaClip = map[string]float64{"lyria-3-clip-preview": 0.04, "lyria-3-pro-preview": 0.08, "lyria-3.5": 0.08}

// Estimate is a pre-call figure and where it came from.
type Estimate struct {
	USD   float64 `json:"usd"`
	Basis string  `json:"basis"`
}

func round4(v float64) float64 { return math.Round(v*1e4) / 1e4 }

func clampN(n, lo, hi int) int {
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}

// imageEstimate is design_generate's and design_edit's per-call estimate for a provider.
func (m *mod) imageEstimate(ctx context.Context, provider, model, quality, size, output string, n int) Estimate {
	n = clampN(n, 1, 4)
	per, basis := 0.0, ""
	switch provider {
	case "codex-imagegen":
		per, basis = 0, "codex-imagegen uses the ChatGPT subscription: no per-call cost"
	case "openai-api":
		if quality == "" {
			quality = "medium"
		}
		if size == "" {
			size = "1024x1024"
		}
		p, ok := openaiImage[[2]string{quality, size}]
		if !ok {
			p = 0.25 // the table's top price, for a quality or size it does not list
		}
		per, basis = p, "OpenAI table price for quality="+quality+" size="+size
	case "google-api":
		if model == "" {
			model = googleImageDefault
		}
		p, ok := googleImage[model]
		if !ok {
			p = 0.134
		}
		per, basis = p, "Google table price for "+model
	case "recraft":
		if output == "" || output == "vector" {
			per, basis = 0.08, "Recraft table price (vector)"
		} else {
			per, basis = 0.04, "Recraft table price (raster)"
		}
	case "retro-diffusion":
		style := model
		if style == "" {
			style = "rd_plus__default"
		}
		p, ok := retroImage[strings.SplitN(style, "__", 2)[0]]
		if !ok {
			p = 0.18
		}
		per, basis = p, "Retro Diffusion table price for "+style
	case "pixellab":
		per, basis = 0.02, "PixelLab example price per call (the suite logs the reported usage)"
	case "openrouter":
		if model == "" {
			model = openrouterDefaultModel
		}
		if v, ok := m.openrouterEstimate(ctx, model); ok {
			per, basis = v, "design_models estimate_usd for "+model
		} else if strings.Contains(strings.ToLower(model), "vector") {
			per, basis = openrouterVector, "OpenRouter default (design_models unavailable)"
		} else {
			per, basis = openrouterRaster, "OpenRouter default (design_models unavailable)"
		}
	default:
		per, basis = unknownPerUnit, "no price table for provider "+provider+": a high default"
	}
	if n > 1 {
		basis += " x" + itoa(n)
	}
	return Estimate{USD: round4(per * float64(n)), Basis: basis}
}

// openrouterEstimate asks the design suite (design_models, a free read) for the model's
// pre-submit estimate.
func (m *mod) openrouterEstimate(ctx context.Context, model string) (float64, bool) {
	ctx, cancel := context.WithTimeout(ctx, estimateTimeout)
	defer cancel()
	raw, err := m.suite(suiteDesign).call(ctx, "design_models", map[string]any{"provider": "openrouter", "query": model, "limit": 40})
	if err != nil {
		return 0, false
	}
	var out struct {
		Models []struct {
			ID       string   `json:"id"`
			Estimate *float64 `json:"estimate_usd"`
		} `json:"models"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return 0, false
	}
	for _, x := range out.Models {
		if x.ID == model && x.Estimate != nil && *x.Estimate >= 0 {
			return *x.Estimate, true
		}
	}
	return 0, false
}

// ttsEstimate mirrors gen.tts_estimate (characters, not bytes).
func ttsEstimate(provider, text string) Estimate {
	chars := float64(utf8.RuneCountInString(text))
	switch provider {
	case "kokoro":
		return Estimate{0, "kokoro runs locally: free"}
	case "elevenlabs":
		return Estimate{round4(chars * elevenTTSPerChar), "ElevenLabs rough price per character (credits)"}
	case "gemini":
		v := round4(chars / 1000 * geminiTTSPer1k)
		if v == 0 {
			v = 0.001
		}
		return Estimate{v, "Gemini TTS rough price per 1k characters"}
	case "openai":
		return Estimate{round4(math.Max(chars/openaiCharsPerMin, 0.1) * openaiTTSPerMin), "OpenAI TTS rough price per spoken minute"}
	}
	return Estimate{unknownPerUnit, "no price table for provider " + provider + ": a high default"}
}

func sfxEstimate(variations int) Estimate {
	n := clampN(variations, 1, 4)
	return Estimate{round4(elevenSFXPerCall * float64(n)), "ElevenLabs rough price per sound effect x" + itoa(n)}
}

func musicEstimate(provider, model string, seconds float64) Estimate {
	if provider == "" || provider == "elevenlabs" {
		if seconds <= 0 {
			seconds = 60
		}
		return Estimate{round4(seconds / 60 * elevenMusicPerMin), "ElevenLabs rough price per minute of music"}
	}
	if model == "" {
		model = "lyria-3-clip-preview"
	}
	p, ok := lyriaClip[model]
	if !ok {
		p = 0.08
	}
	return Estimate{p, "Lyria rough price per clip (" + model + ")"}
}

// isEstimateNote says whether a suite's cost note marks its figure as an estimate or a table
// price rather than a billed or computed cost.
func isEstimateNote(note string) bool {
	n := strings.ToLower(note)
	return strings.Contains(n, "estimate") || strings.Contains(n, "table") || strings.Contains(n, "unknown")
}

func itoa(n int) string { return strconv.Itoa(n) }
