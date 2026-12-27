package engine

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// Version は dir のビルドに使うエンジンのバージョンを返す。
func Version(ctx context.Context, e Engine, dir, explicit string) (string, error) {
	switch v := e.(type) {
	case *Unity:
		// --unity-path で別のバージョンを使う場合は、開いた時点でプロジェクトが
		// 変換されるまで分からないため、プロジェクトの記録に従う。
		if ver := projectUnityVersion(dir); ver != "" {
			return ver, nil
		}
		return "", fmt.Errorf("Unity のバージョンを読み取れません (ProjectSettings/ProjectVersion.txt)")
	case *Godot:
		bin, err := v.resolveExec(explicit)
		if err != nil {
			return "", err
		}
		out, err := exec.CommandContext(ctx, bin, "--version").Output()
		if err != nil {
			return "", fmt.Errorf("Godot のバージョンを確認できません: %w", err)
		}
		return parseGodotVersion(string(out))
	}
	return "", fmt.Errorf("未対応のエンジンです: %s", e.Name())
}

// parseGodotVersion は `godot --version` の出力（例: 4.7.1.stable.official.a13da4feb）を読む。
func parseGodotVersion(out string) (string, error) {
	ver, _, ok := strings.Cut(strings.TrimSpace(out), ".stable")
	if !ok || ver == "" {
		return "", fmt.Errorf("安定版の Godot ではないため、unityroom のバージョンを選べません: %s", strings.TrimSpace(out))
	}
	return ver, nil
}
