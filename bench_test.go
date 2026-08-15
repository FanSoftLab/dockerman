package main

import (
	"fmt"
	"testing"
)

var benchContainers = func() []ContainerItem {
	items := make([]ContainerItem, 40)
	for i := range items {
		items[i] = ContainerItem{
			ID:    fmt.Sprintf("abc123def456%02d", i),
			Name:  fmt.Sprintf("service-name-%02d", i),
			Image: "nginx:latest",
			State: "running",
			Ports: "8080/tcp",
		}
	}
	return items
}()

var benchFiles = func() []FileItem {
	items := make([]FileItem, 40)
	for i := range items {
		items[i] = FileItem{
			Name:  fmt.Sprintf("file_or_dir_name_%02d.txt", i),
			Size:  int64(i * 1024),
			IsDir: i%5 == 0,
			Mode:  "-rw-r--r--",
		}
	}
	return items
}()

func BenchmarkRenderContainers(b *testing.B) {
	styles := DefaultStyles()
	tv := NewTableView(styles)
	tv.SetDimensions(120, 40)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = tv.RenderContainers(benchContainers, 10)
	}
}

func BenchmarkRenderFiles(b *testing.B) {
	styles := DefaultStyles()
	tv := NewTableView(styles)
	sel := map[int]bool{5: true, 10: true, 15: true}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = tv.RenderFiles(benchFiles, 10, sel, 60, 28)
	}
}

func BenchmarkTruncateString(b *testing.B) {
	short := "service-name-01"
	long := "this-is-a-reasonably-long-container-name-here-xyz"
	b.ReportAllocs()
	b.Run("nontrunc", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_ = truncateString(short, 30)
		}
	})
	b.Run("trunc", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_ = truncateString(long, 20)
		}
	})
}
