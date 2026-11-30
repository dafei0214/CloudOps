package agent

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func archiveKind(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.HasSuffix(n, ".zip"):
		return "zip"
	case strings.HasSuffix(n, ".tar.gz"), strings.HasSuffix(n, ".tgz"):
		return "tgz"
	case strings.HasSuffix(n, ".tar"):
		return "tar"
	case strings.HasSuffix(n, ".gz"):
		return "gz"
	}
	return ""
}

// writeArchive packs srcs (files or directories) into dest. Each source is
// stored under its base name. skip (optional) is a directory left out, used
// when a backup destination lies inside the source tree.
func writeArchive(dest string, srcs []string, skip string) (int, error) {
	kind := archiveKind(dest)
	if kind == "" || kind == "gz" {
		return 0, errors.New("仅支持 .zip / .tar.gz / .tgz / .tar")
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var zw *zip.Writer
	var tw *tar.Writer
	var gz *gzip.Writer
	switch kind {
	case "zip":
		zw = zip.NewWriter(f)
	case "tgz":
		gz = gzip.NewWriter(f)
		tw = tar.NewWriter(gz)
	case "tar":
		tw = tar.NewWriter(f)
	}
	count := 0
	destAbs, _ := filepath.Abs(dest)
	for _, src := range srcs {
		base := filepath.Dir(src)
		err := filepath.Walk(src, func(path string, info fs.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if path == destAbs {
				return nil
			}
			if skip != "" && info.IsDir() && path == skip {
				return filepath.SkipDir
			}
			rel, err := filepath.Rel(base, path)
			if err != nil {
				return err
			}
			name := filepath.ToSlash(rel)
			mode := info.Mode()
			if !mode.IsRegular() && !mode.IsDir() && mode&fs.ModeSymlink == 0 {
				return nil // sockets, devices, pipes
			}
			if zw != nil {
				if mode&fs.ModeSymlink != 0 {
					return nil // zip has no portable symlinks
				}
				hdr, err := zip.FileInfoHeader(info)
				if err != nil {
					return err
				}
				hdr.Name = name
				if info.IsDir() {
					hdr.Name += "/"
					_, err = zw.CreateHeader(hdr)
					return err
				}
				hdr.Method = zip.Deflate
				w, err := zw.CreateHeader(hdr)
				if err != nil {
					return err
				}
				count++
				return copyFile(w, path)
			}
			link := ""
			if mode&fs.ModeSymlink != 0 {
				if link, err = os.Readlink(path); err != nil {
					return err
				}
			}
			hdr, err := tar.FileInfoHeader(info, link)
			if err != nil {
				return err
			}
			hdr.Name = name
			if info.IsDir() {
				hdr.Name += "/"
			}
			if err := tw.WriteHeader(hdr); err != nil {
				return err
			}
			if mode.IsRegular() {
				count++
				return copyFile(tw, path)
			}
			return nil
		})
		if err != nil {
			return count, err
		}
	}
	if zw != nil {
		if err := zw.Close(); err != nil {
			return count, err
		}
	}
	if tw != nil {
		if err := tw.Close(); err != nil {
			return count, err
		}
	}
	if gz != nil {
		if err := gz.Close(); err != nil {
			return count, err
		}
	}
	return count, f.Sync()
}

func copyFile(w io.Writer, path string) error {
	r, err := os.Open(path)
	if err != nil {
		return err
	}
	defer r.Close()
	_, err = io.Copy(w, r)
	return err
}

// safeJoin joins an archive entry name onto dest, refusing entries that would
// escape it ("zip slip": ../../etc/passwd or absolute names).
func safeJoin(dest, name string) (string, error) {
	name = strings.ReplaceAll(name, `\`, "/")
	if strings.HasPrefix(name, "/") || filepath.IsAbs(name) || strings.Contains(name, ":") && filepath.VolumeName(name) != "" {
		return "", fmt.Errorf("非法路径: %s", name)
	}
	target := filepath.Join(dest, filepath.FromSlash(name))
	if target != dest && !strings.HasPrefix(target, dest+string(os.PathSeparator)) {
		return "", fmt.Errorf("非法路径: %s", name)
	}
	return target, nil
}

// extractArchive unpacks src into dest. Symlinks and special files are
// skipped (counted in the second result) rather than recreated.
func extractArchive(src, dest string) (int, int, error) {
	kind := archiveKind(src)
	if kind == "" {
		return 0, 0, errors.New("仅支持解压 .zip / .tar.gz / .tgz / .tar / .gz")
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return 0, 0, err
	}
	dest = filepath.Clean(dest)
	count, skipped := 0, 0
	writeOut := func(target string, r io.Reader, mode fs.FileMode) error {
		if _, err := os.Lstat(target); err == nil {
			return fmt.Errorf("目标已存在: %s（请换一个解压目录）", target)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		w, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode.Perm()|0o200)
		if err != nil {
			return err
		}
		_, err = io.Copy(w, r)
		cerr := w.Close()
		if err == nil {
			err = cerr
		}
		count++
		return err
	}
	switch kind {
	case "zip":
		zr, err := zip.OpenReader(src)
		if err != nil {
			return 0, 0, err
		}
		defer zr.Close()
		for _, zf := range zr.File {
			target, err := safeJoin(dest, zf.Name)
			if err != nil {
				return count, skipped, err
			}
			if zf.FileInfo().IsDir() {
				if err := os.MkdirAll(target, 0o755); err != nil {
					return count, skipped, err
				}
				continue
			}
			if !zf.Mode().IsRegular() {
				skipped++
				continue
			}
			rc, err := zf.Open()
			if err != nil {
				return count, skipped, err
			}
			err = writeOut(target, rc, zf.Mode())
			rc.Close()
			if err != nil {
				return count, skipped, err
			}
		}
	case "gz":
		f, err := os.Open(src)
		if err != nil {
			return 0, 0, err
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return 0, 0, err
		}
		name := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
		target, err := safeJoin(dest, name)
		if err != nil {
			return 0, 0, err
		}
		return 1, 0, writeOut(target, gz, 0o644)
	default: // tar / tgz
		f, err := os.Open(src)
		if err != nil {
			return 0, 0, err
		}
		defer f.Close()
		var r io.Reader = f
		if kind == "tgz" {
			gz, err := gzip.NewReader(f)
			if err != nil {
				return 0, 0, err
			}
			r = gz
		}
		tr := tar.NewReader(r)
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return count, skipped, err
			}
			target, err := safeJoin(dest, hdr.Name)
			if err != nil {
				return count, skipped, err
			}
			switch hdr.Typeflag {
			case tar.TypeDir:
				if err := os.MkdirAll(target, 0o755); err != nil {
					return count, skipped, err
				}
			case tar.TypeReg:
				if err := writeOut(target, tr, fs.FileMode(hdr.Mode)); err != nil {
					return count, skipped, err
				}
			default:
				skipped++
			}
		}
	}
	return count, skipped, nil
}
