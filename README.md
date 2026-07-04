# scriptgen

`scriptgen` は、YAMLファイルの値をGoテンプレートへ埋め込み、指定したフルパスへファイルを生成するコマンドラインツールです。

## 設計

- `-tpl`: テンプレートファイルのフルパスを指定します。必須です。
- `-in`: YAMLファイルのフルパスを指定します。必須です。
- `-out`: 生成するファイルのフルパスを指定します。必須です。
- `-log`: ログファイルのフルパスを指定します。任意です。

内部処理は次の順序です。

1. コマンドライン引数を解析します。
2. 必須パラメータとフルパス指定を検証します。
3. `-log` が指定されていればログファイルを開きます。
4. YAMLファイルを `map[string]any` として読み込みます。
5. `text/template` でテンプレートを読み込み、YAMLの値を埋め込みます。
6. 生成結果を `-out` のファイルへ書き込みます。
7. 実行中の進捗は標準出力へ表示します。エラーは標準エラー出力へ表示します。
8. `-log` が指定されている場合は、標準出力と同じ進捗をログファイルにも書き込みます。

## テンプレート例

`C:\work\template.txt`

```txt
Hello {{ .name }}
Port: {{ .app.port }}
```

## YAML例

`C:\work\values.yaml`

```yaml
name: Taro
app:
  port: 8080
```

## 実行例

```powershell
scriptgen.exe -tpl C:\work\template.txt -in C:\work\values.yaml -out C:\work\output.txt -log C:\work\scriptgen.log
```

ログが不要な場合は `-log` を省略できます。

```powershell
scriptgen.exe -tpl C:\work\template.txt -in C:\work\values.yaml -out C:\work\output.txt
```

## ビルド

```powershell
go mod tidy
go build -o scriptgen.exe .
```
