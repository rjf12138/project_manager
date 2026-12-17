package core

import (
	"path/filepath"
	"testing"
)

func TestSolutionRegistryRegisterOrderAndRemove(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PM_CONFIG_ROOT", root)
	if got, want := SolutionRegistryPath(), filepath.Join(root, "solutions.json"); got != want {
		t.Fatalf("SolutionRegistryPath = %q, want %q", got, want)
	}

	a := filepath.Join(root, "a.pmsln")
	b := filepath.Join(root, "b.pmsln")
	if err := RegisterSolution(a); err != nil {
		t.Fatal(err)
	}
	if err := RegisterSolution(b); err != nil {
		t.Fatal(err)
	}
	reg := LoadSolutionRegistry()
	if len(reg.Solutions) != 2 || reg.Solutions[0] != b || reg.Solutions[1] != a || reg.Last != b {
		t.Fatalf("registry = %+v, want [b a] last=b", reg)
	}

	// 重复注册会置顶并去重
	if err := RegisterSolution(a); err != nil {
		t.Fatal(err)
	}
	reg = LoadSolutionRegistry()
	if len(reg.Solutions) != 2 || reg.Solutions[0] != a || reg.Last != a {
		t.Fatalf("registry after re-register = %+v, want [a b] last=a", reg)
	}

	reg.Remove(b)
	if err := reg.Save(); err != nil {
		t.Fatal(err)
	}
	reg = LoadSolutionRegistry()
	if len(reg.Solutions) != 1 || reg.Solutions[0] != a || reg.Last != a {
		t.Errorf("registry after remove = %+v, want [a] last=a", reg)
	}
}

// newSolutionFixture 创建包含两个项目的临时工作区，返回工作区路径与 pmsln 文件路径
