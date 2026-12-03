package media

// TSReadExArgs は tsreadex（https://github.com/xtne6f/tsreadex）の引数。標準入力の TS を整えて標準出力に流す。
//
// 放送の TS は番組の切り替わりで音声の数や PID が変わり、ffmpeg はそれを扱えずに止まることがある。
// 先頭のサービスだけを選んで PID を固定し、ストリームの構成が変わらないようにする。
var TSReadExArgs = []string{
	// EIT（番組表）などの不要なパケットを捨てる
	"-x", "18/38/39",
	// PAT の先頭のサービスだけを出す。PID は固定される（映像 0x100、第 1 音声 0x110 など）
	"-n", "-1",
	// 第 1 音声がなければ無音で補う。二か国語の分離は ffmpeg の -dual_mono_mode に任せる
	"-a", "1",
	// 字幕と文字スーパーは今は使わないので消し、ffmpeg の解析対象を減らす
	"-c", "2",
	"-u", "2",
	"-",
}
