package filesys

import (
	"io/fs"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFSRecursiveLimit(t *testing.T) {
	vfs := NewVirtualFs()
	vfs.AddFile("1.txt", "123")
	vfs.AddFile("1/2.txt", "123")
	vfs.AddFile("1/2/3.txt", "123")
	vfs.AddFile("1/2/3/4.txt", "123")
	vfs.AddFile("1/2/3/4/5.txt", "123")
	vfs.AddFile("1/2/3/4/5/6.txt", "123")

	count := 0
	Recursive(".", WithFileSystem(vfs), WithFileLimit(1), WithFileStat(func(name string, info fs.FileInfo) error {
		count++
		t.Logf("name: %s, info: %v", name, info)
		return nil
	}))
	require.Equal(t, count, 1)
}

func TestFSRecursiveLimit2(t *testing.T) {
	vfs := NewVirtualFs()
	vfs.AddFile("1.txt", "123")
	vfs.AddFile("1/2.txt", "123")
	vfs.AddFile("1/2/3.txt", "123")
	vfs.AddFile("1/2/3/4.txt", "123")
	vfs.AddFile("1/2/3/4/5.txt", "123")
	vfs.AddFile("1/2/3/4/5/6.txt", "123")

	count := 0
	Recursive(".", WithFileSystem(vfs), WithFileLimit(100), WithFileStat(func(name string, info fs.FileInfo) error {
		count++
		t.Logf("name: %s, info: %v", name, info)
		return nil
	}))
	require.Equal(t, count, 6)
}

func TestFSRecursiveLimit3(t *testing.T) {
	vfs := NewVirtualFs()
	vfs.AddFile("1.txt", "123")
	vfs.AddFile("1/2.txt", "123")
	vfs.AddFile("1/2/3.txt", "123")
	vfs.AddFile("1/2/3/4.txt", "123")
	vfs.AddFile("1/2/3/4/5.txt", "123")
	vfs.AddFile("1/2/3/4/5/6.txt", "123")

	count := 0
	Recursive(".", WithFileSystem(vfs), WithFileLimit(6), WithFileStat(func(name string, info fs.FileInfo) error {
		count++
		t.Logf("name: %s, info: %v", name, info)
		return nil
	}))
	require.Equal(t, count, 6)
}

func TestFSRecursiveStatExStopsWholeWalk(t *testing.T) {
	vfs := NewVirtualFs()
	vfs.AddFile("a/b.txt", "first")
	vfs.AddFile("a/c.txt", "next in the same directory")
	vfs.AddFile("z.txt", "next in the root directory")

	var visited []string
	err := Recursive(".", WithFileSystem(vfs), withYaklangStatEx(func(isDir bool, path string, _ fs.FileInfo, stop func()) {
		visited = append(visited, path)
		if !isDir {
			stop()
		}
	}))
	require.NoError(t, err)
	require.Equal(t, []string{"a", "a/b.txt"}, visited)
}
