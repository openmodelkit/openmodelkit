package verify

import "testing"

func TestPublisherPatterns(t *testing.T) {
	if !hfResolve.MatchString("https://huggingface.co/unsloth/Qwen4-35B-A3B-GGUF/resolve/abc/UD-Q4_K_M/x.gguf") {
		t.Error("Hugging Face resolve URL not recognized")
	}
	m := ghDownload.FindStringSubmatch("https://github.com/astral-sh/python-build-standalone/releases/download/20261211/cpython-3.12.16%2B20261211-aarch64-apple-darwin-install_only.tar.gz")
	if m == nil || m[1] != "astral-sh" || m[3] != "20261211" {
		t.Errorf("GitHub release URL: %v", m)
	}
	if p := pypiFile.FindStringSubmatch("https://files.pythonhosted.org/packages/ab/cd/ef/mlx-0.32.5-cp312-cp312-macosx_14_0_arm64.whl"); p == nil || p[1] != "mlx-0.32.5-cp312-cp312-macosx_14_0_arm64.whl" {
		t.Errorf("PyPI URL: %v", p)
	}
}
