package stage

import "encoding/json"

// Example is a built-in scenario: shown in the view to duplicate, never inserted on its own.
type Example struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Width       int    `json:"width"`
	Steps       []Step `json:"steps"`
}

// examples are the built-in scenarios, as JSON so they read as a director writes them. Each must
// validate (TestExamplesValidate) and pass when recorded.
var examples = []struct {
	id, title, description string
	width                  int
	steps                  string
}{
	{
		id: "example:tour-of-create", title: "Tour of Create", width: defaultWidth,
		description: "Create from the top: pick what to make, describe it, choose the provider, and see the estimate before anything is spent. Nothing is generated.",
		steps: `[
			{"op": "caption", "text": "Create: make an image, a sound, a voice line or music", "ms": 3500},
			{"op": "open", "view": "create"},
			{"op": "wait", "ms": 2000},
			{"op": "point", "text": "Image"},
			{"op": "wait", "ms": 600},
			{"op": "caption", "text": "Describe what you want in a sentence", "ms": 3500},
			{"op": "type", "label": "What to make: subject, style, framing", "text": "A neon fox in a rainy alley, pixel art"},
			{"op": "wait", "ms": 1500},
			{"op": "caption", "text": "Pick the provider, the style and the size", "ms": 3500},
			{"op": "point", "text": "Provider"},
			{"op": "wait", "ms": 1800},
			{"op": "wait_text", "text": "Estimated", "timeout_ms": 10000},
			{"op": "caption", "text": "The estimate shows before anything is spent", "ms": 4000},
			{"op": "point", "text": "Estimated"},
			{"op": "wait", "ms": 2500},
			{"op": "caption", "text": "Generate asks you first when a call is over your limits", "ms": 3500},
			{"op": "point", "text": "Generate"},
			{"op": "wait", "ms": 2000},
			{"op": "caption", "text": "Sound effects, voice and music work the same way", "ms": 4500},
			{"op": "click", "text": "Sound effect"},
			{"op": "wait", "ms": 1800},
			{"op": "click", "text": "Voice"},
			{"op": "wait", "ms": 1800},
			{"op": "click", "text": "Music"},
			{"op": "wait", "ms": 2500}
		]`,
	},
	{
		id: "example:projects-on-a-phone", title: "Projects on a phone", width: phoneWidth,
		description: "Projects at phone width: two projects seeded, open one, make it current, see its spend, and back to the list.",
		steps: `[
			{"op": "api", "method": "POST", "path": "/api/m/projects/projects", "body": {"name": "Channel 404", "description": "The glitch video series", "tags": ["video", "glitch"]}},
			{"op": "api", "method": "POST", "path": "/api/m/projects/projects", "body": {"name": "Game dev assets", "description": "Sprites and sounds for the sandbox game", "tags": ["game-dev", "sandbox"]}},
			{"op": "caption", "text": "Projects: what the work is for", "ms": 3000},
			{"op": "open", "view": "projects"},
			{"op": "wait", "ms": 2000},
			{"op": "caption", "text": "Each has tags: the buckets spend is tied to", "ms": 3500},
			{"op": "point", "text": "Channel 404"},
			{"op": "wait", "ms": 800},
			{"op": "click", "text": "Channel 404"},
			{"op": "wait", "ms": 1500},
			{"op": "caption", "text": "Make it current: media calls are recorded under it", "ms": 3500},
			{"op": "point", "text": "Set as current"},
			{"op": "click", "text": "Set as current"},
			{"op": "wait_text", "text": "Clear current", "timeout_ms": 5000},
			{"op": "wait", "ms": 1200},
			{"op": "caption", "text": "Add a tag as you go", "ms": 3500},
			{"op": "type", "label": "Add a tag", "text": "youtube"},
			{"op": "key", "key": "Enter"},
			{"op": "wait", "ms": 1500},
			{"op": "caption", "text": "Spend, assets and related things, per project", "ms": 3500},
			{"op": "point", "text": "Spend"},
			{"op": "wait", "ms": 2000},
			{"op": "click", "label": "Back to the projects"},
			{"op": "wait", "ms": 1000},
			{"op": "point", "text": "current"},
			{"op": "wait", "ms": 2500}
		]`,
	},
}

// Examples are the built-in scenarios.
func Examples() []Example {
	out := make([]Example, 0, len(examples))
	for _, e := range examples {
		steps, errs := parseSteps(json.RawMessage(e.steps))
		if len(errs) > 0 {
			panic(e.id + ": " + stepsError(errs).Error()) // built in: a bad one is a build error (TestExamplesValidate)
		}
		out = append(out, Example{ID: e.id, Title: e.title, Description: e.description, Width: e.width, Steps: steps})
	}
	return out
}
