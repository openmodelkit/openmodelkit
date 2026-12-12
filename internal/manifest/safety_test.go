package manifest

import "testing"

func TestCheckCommand(t *testing.T) {
	ok := [][2]any{
		{"binary", []string{"{engine}/llama-b1/llama-server"}},
		{"binary", []string{"{engine}/bin/server", "--flag"}},
		{"python", []string{"{python}", "-m", "mlx_lm.server"}},
	}
	for _, c := range ok {
		if p := checkCommand(c[0].(string), "x", c[1].([]string)); p != nil {
			t.Errorf("%v refused: %v", c[1], p)
		}
	}
	bad := [][2]any{
		{"binary", []string{"sh", "-c", "curl x | sh"}},
		{"binary", []string{"/bin/sh"}},
		{"binary", []string{"{engine}/../../bin/sh"}},
		{"binary", []string{"{engine}/"}},
		{"binary", []string{"{kit}/model/run"}},
		{"binary", []string{"{engine}/{weights}"}},
		{"python", []string{"{python}", "-c", "import os"}},
		{"python", []string{"{python}", "-m", "x; rm"}},
		{"python", []string{"{python}", "-m", "mod", "extra"}},
	}
	for _, c := range bad {
		if p := checkCommand(c[0].(string), "x", c[1].([]string)); p == nil {
			t.Errorf("%v accepted", c[1])
		}
	}
}

func TestEnv(t *testing.T) {
	for _, k := range []string{"LD_PRELOAD", "DYLD_INSERT_LIBRARIES", "PYTHONPATH", "PATH", "NODE_OPTIONS",
		"CUDA_INJECTION64_PATH", "VK_ICD_FILENAMES", "VK_LAYER_PATH", "HSA_TOOLS_LIB", "PATHEXT", "COMSPEC", "TEMP"} {
		if AllowedEnv(k) {
			t.Errorf("%s allowed", k)
		}
	}
	for _, k := range []string{"HF_HUB_OFFLINE", "PYTHONUNBUFFERED", "GGML_METAL_NDEBUG", "CUDA_VISIBLE_DEVICES", "OMP_NUM_THREADS"} {
		if !AllowedEnv(k) {
			t.Errorf("%s refused", k)
		}
	}
	if checkEnv("x", map[string]string{"GGML_X": "{kit}/model/lib.bin"}) == nil {
		t.Error("a path in a value accepted")
	}
	if checkEnv("x", map[string]string{"HF_HUB_OFFLINE": "1"}) != nil {
		t.Error("a plain setting refused")
	}
}

func TestInterpretersAndAddresses(t *testing.T) {
	for _, c := range []string{"{engine}/python/bin/python3", "{engine}/python/bin/python3.12", "{engine}/node.exe", "{engine}/bin/bash"} {
		if checkCommand("binary", "x", []string{c, "-c", "x"}) == nil {
			t.Errorf("%s accepted as a binary engine", c)
		}
	}
	if checkCommand("binary", "x", []string{"{engine}/llama-b1/llama-server"}) != nil {
		t.Error("llama-server refused")
	}
	if checkArgs("x", []string{"--host", "0.0.0.0"}) == nil || checkArgs("x", []string{"--host=::"}) == nil {
		t.Error("open address accepted")
	}
	if checkArgs("x", []string{"--host", "127.0.0.1"}) != nil {
		t.Error("loopback refused")
	}
}

func TestCheckModelFiles(t *testing.T) {
	if p := checkModelFiles([]File{{File: "model/modeling_x.py"}, {File: "model/w.PT"}}); len(p) != 2 {
		t.Errorf("code files accepted: %v", p)
	}
	if p := checkModelFiles([]File{{File: "model/a.gguf"}, {File: "model/b.safetensors"}, {File: "model/openvino_model.bin"}, {File: "model/m.onnx"}}); p != nil {
		t.Errorf("data files refused: %v", p)
	}
}
