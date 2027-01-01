package controlplane

import (
	"errors"
	"strings"

	"homelab-agent/internal/auth"
)

func siliconSpecs() []ActionSpec {
	return []ActionSpec{
		{
			Name:        "silicon.status",
			Tier:        "L0",
			Scope:       auth.ScopeRead,
			Capability:  "silicon",
			Description: "Inspect cross-node silicon acceleration status (M5 oMLX/ANE/VideoToolbox, M4a Small-Model Hub & MemoryBudgetedPool, NucBox Intel N100 QSV/VAAPI, Flash Multimodal Index, and Waves 1-5 formal verification proofs)",
			TimeoutSec:  35,
			validate: func(args map[string]any) error {
				if err := optionalBoolArg(args, "verify"); err != nil {
					return err
				}
				if err := validatePhoneHostArg(strArg(args, "nucboxHost")); err != nil {
					return errors.New("invalid nucboxHost")
				}
				if err := validatePhoneHostArg(strArg(args, "m4aHost")); err != nil {
					return errors.New("invalid m4aHost")
				}
				return nil
			},
		},
		{
			Name:        "silicon.media_search",
			Tier:        "L0",
			Scope:       auth.ScopeRead,
			Capability:  "silicon",
			Description: "Search indexed local audio/video transcripts and keyframes by natural-language query, returning exact file paths and monotonic [startSec, endSec] timeline hits",
			TimeoutSec:  15,
			validate: func(args map[string]any) error {
				q := strings.TrimSpace(strArg(args, "query"))
				if q == "" || len(q) > 200 {
					return errors.New("query must be 1-200 characters")
				}
				if strings.ContainsAny(q, "\x00\n\r") {
					return errors.New("query contains forbidden control characters")
				}
				if lim, ok := intArg(args, "limit"); ok && (lim < 1 || lim > 50) {
					return errors.New("limit must be between 1 and 50")
				}
				return nil
			},
		},
	}
}
