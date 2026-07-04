package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"text/template"

	"gopkg.in/yaml.v3"
)

// config はコマンドライン引数から受け取る設定値をまとめる構造体です。
//
// Goでは、関連する値を構造体にまとめておくと、関数の引数が増えすぎることを防げます。
// このCLIではテンプレート、入力YAML、出力先、ログ出力先の4つだけを扱うため、
// main関数から各処理関数へこのconfigを渡していきます。
type config struct {
	templatePath string
	inputPath    string
	outputPath   string
	logPath      string
}

func main() {
	// os.Exitをmainの最後で呼ぶために、実際の処理はrun関数へ分けています。
	// こうしておくと、将来テストを書くときにrunだけを呼び出して検証できます。
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		// エラーはログファイル指定の有無に関係なく、必ず標準エラー出力へ表示します。
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// run はscriptgenの主処理です。
//
// argsにはコマンドライン引数、stdout/stderrには出力先を渡します。
// mainからは実際の標準出力を渡しますが、テストではbytes.Bufferなどを渡せます。
func run(args []string, stdout io.Writer, stderr io.Writer) error {
	cfg, err := parseFlags(args, stderr)
	if err != nil {
		return err
	}

	logger, closeLog, err := newLogger(cfg.logPath, stdout)
	if err != nil {
		return err
	}
	defer closeLog()

	logger.Println("scriptgen started")
	logger.Printf("template file: %s", cfg.templatePath)
	logger.Printf("input yaml: %s", cfg.inputPath)
	logger.Printf("output file: %s", cfg.outputPath)

	values, err := loadYAML(cfg.inputPath)
	if err != nil {
		return fmt.Errorf("failed to load yaml: %w", err)
	}
	logger.Println("yaml loaded")

	rendered, err := renderTemplate(cfg.templatePath, values)
	if err != nil {
		return fmt.Errorf("failed to render template: %w", err)
	}
	logger.Println("template rendered")

	if err := writeOutput(cfg.outputPath, rendered); err != nil {
		return fmt.Errorf("failed to write output: %w", err)
	}
	logger.Println("output written")
	logger.Println("scriptgen finished")

	return nil
}

// parseFlags は -tpl, -in, -out, -log のコマンドライン引数を解析します。
//
// 必須:
//   - -tpl: テンプレートファイルのフルパス
//   - -in: YAMLファイルのフルパス
//   - -out: 生成するファイルのフルパス
//
// 任意:
//   - -log: ログファイルのフルパス
func parseFlags(args []string, stderr io.Writer) (config, error) {
	var cfg config

	fs := flag.NewFlagSet("scriptgen", flag.ContinueOnError)
	fs.SetOutput(stderr)

	fs.StringVar(&cfg.templatePath, "tpl", "", "template file full path")
	fs.StringVar(&cfg.inputPath, "in", "", "input yaml file full path")
	fs.StringVar(&cfg.outputPath, "out", "", "output file full path")
	fs.StringVar(&cfg.logPath, "log", "", "log file full path")

	if err := fs.Parse(args); err != nil {
		return config{}, err
	}

	// ユーザー要件ではフルパス指定なので、空チェックと絶対パスチェックを行います。
	// filepath.IsAbsはWindowsの C:\path\file のようなパスにも対応しています。
	required := map[string]string{
		"-tpl": cfg.templatePath,
		"-in":  cfg.inputPath,
		"-out": cfg.outputPath,
	}
	for name, path := range required {
		if path == "" {
			return config{}, fmt.Errorf("%s is required", name)
		}
		if !filepath.IsAbs(path) {
			return config{}, fmt.Errorf("%s must be a full path: %s", name, path)
		}
	}

	if cfg.logPath != "" && !filepath.IsAbs(cfg.logPath) {
		return config{}, fmt.Errorf("-log must be a full path: %s", cfg.logPath)
	}

	return cfg, nil
}

// newLogger はログ出力用のloggerを作ります。
//
// ログは必ず標準出力へ表示します。
// -log が指定された場合は、標準出力に加えてログファイルにも同じ内容を書き込みます。
// これにより、画面で進捗を見ながら、あとでファイルでも確認できます。
func newLogger(logPath string, stdout io.Writer) (*log.Logger, func(), error) {
	if logPath == "" {
		return log.New(stdout, "", log.LstdFlags), func() {}, nil
	}

	// ログファイルは追記モードで開きます。
	// 同じログファイルを指定して複数回実行した場合、過去のログを残せるためです。
	file, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to open log file: %w", err)
	}

	// io.MultiWriterを使うと、1回のlogger.Printlnで複数の出力先へ同時に書けます。
	writer := io.MultiWriter(stdout, file)
	logger := log.New(writer, "", log.LstdFlags)
	closeLog := func() {
		_ = file.Close()
	}
	return logger, closeLog, nil
}

// loadYAML はYAMLファイルを読み込み、テンプレートへ渡すデータに変換します。
//
// YAMLの例:
//
//	name: Taro
//	app:
//	  port: 8080
//
// テンプレート側では {{ .name }} や {{ .app.port }} として参照できます。
func loadYAML(path string) (map[string]any, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var values map[string]any
	if err := yaml.Unmarshal(content, &values); err != nil {
		return nil, err
	}

	if values == nil {
		return nil, errors.New("yaml must contain a mapping at the root")
	}

	return values, nil
}

// renderTemplate はテンプレートファイルへYAMLの値を埋め込みます。
//
// text/template はGo標準ライブラリのテンプレートエンジンです。
// missingkey=error を指定しているため、テンプレート内で存在しないキーを参照するとエラーになります。
// 例: YAMLに name がないのに {{ .name }} と書くと失敗します。
func renderTemplate(path string, values map[string]any) ([]byte, error) {
	tpl, err := template.New(filepath.Base(path)).
		Option("missingkey=error").
		ParseFiles(path)
	if err != nil {
		return nil, err
	}

	var buffer bytes.Buffer
	if err := tpl.Execute(&buffer, values); err != nil {
		return nil, err
	}

	return buffer.Bytes(), nil
}

// writeOutput は生成結果をファイルへ書き込みます。
//
// 出力先ディレクトリが存在しない場合はエラーにします。
// タイプミスしたパスへ意図せずディレクトリを作らないようにするためです。
func writeOutput(path string, content []byte) error {
	dir := filepath.Dir(path)
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("output directory is not available: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("output parent is not a directory: %s", dir)
	}

	return os.WriteFile(path, content, 0644)
}
