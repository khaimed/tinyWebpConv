package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/chai2010/webp"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
)

type config struct {
	input    string
	output   string
	quality  float64
	lossless bool
	gui      bool
	addr     string
}

func main() {
	cfg, err := parseFlags()
	if err != nil {
		exitWithError(err)
	}

	if cfg.gui {
		if err := runGUI(cfg.addr); err != nil {
			exitWithError(err)
		}
		return
	}

	if err := convertImage(cfg); err != nil {
		exitWithError(err)
	}

	fmt.Printf("Created %s\n", cfg.output)
}

func parseFlags() (config, error) {
	cfg := config{}

	flag.StringVar(&cfg.input, "in", "", "Input image path")
	flag.StringVar(&cfg.output, "out", "", "Output .webp path")
	flag.Float64Var(&cfg.quality, "quality", 80, "WebP quality (0-100)")
	flag.BoolVar(&cfg.lossless, "lossless", false, "Use lossless WebP")
	flag.BoolVar(&cfg.gui, "gui", false, "Start the small browser GUI")
	flag.StringVar(&cfg.addr, "addr", "127.0.0.1:8080", "GUI listen address")
	flag.Parse()

	if cfg.gui {
		return cfg, nil
	}

	if cfg.input == "" {
		return cfg, errors.New("missing required -in flag")
	}

	if cfg.output == "" {
		cfg.output = defaultOutputPath(cfg.input)
	}

	if cfg.quality < 0 || cfg.quality > 100 {
		return cfg, errors.New("quality must be between 0 and 100")
	}

	if !strings.EqualFold(filepath.Ext(cfg.output), ".webp") {
		return cfg, errors.New("output file must use the .webp extension")
	}

	return cfg, nil
}

func convertImage(cfg config) error {
	inputFile, err := os.Open(cfg.input)
	if err != nil {
		return fmt.Errorf("open input: %w", err)
	}
	defer inputFile.Close()

	data, err := io.ReadAll(inputFile)
	if err != nil {
		return fmt.Errorf("read input image: %w", err)
	}

	encoded, err := encodeWebP(data, cfg.quality, cfg.lossless)
	if err != nil {
		return err
	}

	if err := ensureParentDir(cfg.output); err != nil {
		return err
	}

	outputFile, err := os.Create(cfg.output)
	if err != nil {
		return fmt.Errorf("create output: %w", err)
	}
	defer outputFile.Close()

	if _, err := outputFile.Write(encoded); err != nil {
		return fmt.Errorf("write output: %w", err)
	}

	return nil
}

func encodeWebP(data []byte, quality float64, lossless bool) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode input image: %w", err)
	}

	var output bytes.Buffer
	options := &webp.Options{
		Lossless: lossless,
		Quality:  float32(quality),
	}

	if err := webp.Encode(&output, img, options); err != nil {
		return nil, fmt.Errorf("encode webp: %w", err)
	}

	return output.Bytes(), nil
}

func defaultOutputPath(input string) string {
	ext := filepath.Ext(input)
	base := strings.TrimSuffix(input, ext)
	if base == "" {
		return "output.webp"
	}
	return base + ".webp"
}

func ensureParentDir(path string) error {
	dir := filepath.Dir(path)
	if dir == "." || dir == "" {
		return nil
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	return nil
}

func exitWithError(err error) {
	fmt.Fprintf(os.Stderr, "Error: %v\n", err)
	os.Exit(1)
}

func runGUI(addr string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/", guiIndex)
	mux.HandleFunc("/convert", guiConvert)

	fmt.Printf("GUI available at http://%s\n", addr)
	return http.ListenAndServe(addr, mux)
}

func guiIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, guiHTML)
}

func guiConvert(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, "invalid upload", http.StatusBadRequest)
		return
	}

	file, header, err := r.FormFile("image")
	if err != nil {
		http.Error(w, "missing image", http.StatusBadRequest)
		return
	}
	defer file.Close()

	quality, err := parseQuality(r.FormValue("quality"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	lossless := r.FormValue("lossless") == "on"
	data, err := io.ReadAll(file)
	if err != nil {
		http.Error(w, "failed to read image", http.StatusBadRequest)
		return
	}

	encoded, err := encodeWebP(data, quality, lossless)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	filename := strings.TrimSuffix(header.Filename, filepath.Ext(header.Filename)) + ".webp"
	w.Header().Set("Content-Type", "image/webp")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("Content-Length", strconv.Itoa(len(encoded)))
	if _, err := w.Write(encoded); err != nil {
		log.Printf("write response: %v", err)
	}
}

func parseQuality(value string) (float64, error) {
	if value == "" {
		return 80, nil
	}

	quality, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, errors.New("quality must be a number between 0 and 100")
	}
	if quality < 0 || quality > 100 {
		return 0, errors.New("quality must be between 0 and 100")
	}
	return quality, nil
}

func init() {
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "tinyWebpConv converts common image formats to WebP.\n\n")
		fmt.Fprintf(flag.CommandLine.Output(), "Usage:\n")
		fmt.Fprintf(flag.CommandLine.Output(), "  tinywebpconv -in input.png [-out output.webp] [-quality 80] [-lossless]\n")
		fmt.Fprintf(flag.CommandLine.Output(), "  tinywebpconv -gui [-addr 127.0.0.1:8080]\n\n")
		fmt.Fprintf(flag.CommandLine.Output(), "Flags:\n")
		flag.PrintDefaults()
	}
}

const guiHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>tinyWebpConv</title>
  <style>
    :root {
      color-scheme: light;
      --bg: #f4efe7;
      --panel: #fffaf3;
      --ink: #1e1a16;
      --accent: #c8643b;
      --accent-dark: #944524;
      --line: #d8c7b7;
    }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      font-family: Georgia, "Times New Roman", serif;
      background:
        radial-gradient(circle at top left, #ffe6cf 0, transparent 28%),
        linear-gradient(135deg, #f7f0e8, #efe5da);
      color: var(--ink);
      min-height: 100vh;
      display: grid;
      place-items: center;
      padding: 24px;
    }
    .panel {
      width: min(100%, 560px);
      background: var(--panel);
      border: 1px solid var(--line);
      border-radius: 20px;
      padding: 28px;
      box-shadow: 0 18px 50px rgba(78, 46, 28, 0.12);
    }
    h1 {
      margin: 0 0 8px;
      font-size: clamp(2rem, 5vw, 3rem);
      line-height: 0.95;
    }
    p {
      margin: 0 0 22px;
      color: #5f534a;
    }
    form {
      display: grid;
      gap: 16px;
    }
    label {
      display: grid;
      gap: 8px;
      font-size: 0.95rem;
    }
    input[type="file"],
    input[type="number"] {
      width: 100%;
      border: 1px solid var(--line);
      border-radius: 12px;
      padding: 12px 14px;
      background: white;
      font: inherit;
    }
    .row {
      display: grid;
      grid-template-columns: 1fr auto;
      gap: 16px;
      align-items: end;
    }
    .check {
      display: flex;
      gap: 10px;
      align-items: center;
      padding: 12px 14px;
      border: 1px solid var(--line);
      border-radius: 12px;
      background: #fff;
    }
    button {
      border: 0;
      border-radius: 999px;
      padding: 14px 18px;
      font: inherit;
      font-weight: 700;
      color: white;
      background: linear-gradient(180deg, var(--accent), var(--accent-dark));
      cursor: pointer;
    }
    .hint {
      font-size: 0.85rem;
      color: #7a6c61;
      margin-top: 8px;
    }
  </style>
</head>
<body>
  <main class="panel">
    <h1>tinyWebpConv</h1>
    <p>Pick an image, tune the compression, and download a tiny WebP file.</p>
    <form action="/convert" method="post" enctype="multipart/form-data">
      <label>
        Image file
        <input type="file" name="image" accept="image/*" required>
      </label>
      <div class="row">
        <label>
          Quality
          <input type="number" name="quality" min="0" max="100" value="80">
        </label>
        <label class="check">
          <input type="checkbox" name="lossless">
          Lossless
        </label>
      </div>
      <button type="submit">Convert to WebP</button>
    </form>
    <div class="hint">Run with <code>./tinywebpconv -gui</code>, then open the local address shown in the terminal.</div>
  </main>
</body>
</html>
`
