package engine

import "testing"

func TestAcceleratorLoras(t *testing.T) {
	const base = "minimax_h3_fl2va_pruned_int8_convrot.safetensors"
	for _, c := range []struct {
		ck, lora, sampler string
		steps             int
		shift             string
	}{
		{base, "none", "euler", 25, "6/3"},
		{base, "minimax_h3_fl2v_turbo_8step_v1.0_768p_comfyui_bf16.safetensors", "euler", 8, "6/3"},
		{base, "H3-LightX2V-8step.safetensors", "euler", 8, "6/3"},
		{base, "anyflow2_h3_t2va_33b_4step_bf16.safetensors", "euler", 4, "12/3"},
		{"minimax_h3_ref2va_int8.safetensors", "anyflow2_h3_ref2va_33b_4step_bf16.safetensors", "euler", 4, "12/3"},
		{"minimax_h3_ref2va_int8.safetensors", "pika_h3_flex_ref2va_v1_bf16.safetensors", "lcm", 6, ""},
		{"10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors", "none", "euler", 8, ""},
		{"fasth3_omniref_8step_pruned_int8_convrot.safetensors", "none", "euler", 8, "6/3"},
		{"minimax_h3_image_pruned_int8_convrot.safetensors", "none", "", 0, ""},
	} {
		s := SamplingFor(c.ck, c.lora)
		if s.Sampler != c.sampler || s.Steps != c.steps || s.Shift != c.shift {
			t.Errorf("%s + %s: %+v", c.ck, c.lora, s)
		}
	}
	six := 6 // another step count keeps the shift the LoRA was made for
	if s := WithSteps(SamplingFor(base, "anyflow2_4step.safetensors"), &six, base, "anyflow2_4step.safetensors"); s.Steps != 6 || s.Shift != "12/3" {
		t.Errorf("6 steps: %+v", s)
	}
}
