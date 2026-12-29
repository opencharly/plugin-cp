package cp

import (
	"archive/tar"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/opencharly/spec/callerror"
)

// pack writes the file or directory source as a tar archive with the one top entry name. A symbolic link in it
// stays a link. Who owns a file here says nothing there, so no owner is sent.
func pack(to io.Writer, source, name string) error {
	archive := tar.NewWriter(to)
	err := filepath.WalkDir(source, func(at string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		below, err := filepath.Rel(source, at)
		if err != nil {
			return err
		}
		return packEntry(archive, at, path.Join(name, filepath.ToSlash(below)), info)
	})
	if err != nil {
		return err
	}
	return archive.Close()
}

func packEntry(archive *tar.Writer, at, name string, info fs.FileInfo) error {
	link := ""
	switch info.Mode().Type() {
	case 0, fs.ModeDir:
	case fs.ModeSymlink:
		var err error
		if link, err = os.Readlink(at); err != nil {
			return err
		}
	default:
		return callerror.Errorf("invalid", "%s is no file, directory or symbolic link, so it cannot be copied", at)
	}
	header, err := tar.FileInfoHeader(info, link)
	if err != nil {
		return err
	}
	header.Name, header.Uid, header.Gid, header.Uname, header.Gname = name, 0, 0, "", ""
	if err := archive.WriteHeader(header); err != nil || !info.Mode().IsRegular() {
		return err
	}
	file, err := os.Open(at)
	if err != nil {
		return err
	}
	_, err = io.Copy(archive, file)
	return errors.Join(err, file.Close())
}

// unpack puts the one top entry of the archive that fill writes at target, or under the name own into target when that is
// a directory. How the archive names it does not count: for a symbolic link it may be what the link leads to. The
// files get their place only when the whole archive has arrived, and none lands outside of it: an os.Root holds them.
func unpack(target, own string, fill func(io.Writer) error) (err error) {
	directory, name := filepath.Split(target)
	if info, err := os.Stat(target); err == nil && info.IsDir() {
		directory, name = target, own
	}
	root, err := os.OpenRoot(filepath.Clean(directory))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	temporary := ".charly-cp-" + rand.Text()
	defer func() { err = errors.Join(err, root.RemoveAll(temporary)) }()

	archive, write := io.Pipe()
	defer func() { _ = archive.Close() }()                // so that fill ends when nobody reads any more
	go func() { _ = write.CloseWithError(fill(write)) }() // it never fails, and extract answers what fill did
	modes, err := extract(root, temporary, archive)
	if err != nil {
		return err
	}
	if there, err := root.Lstat(name); err == nil && there.IsDir() {
		return callerror.Errorf("conflict", "%s is there already and is a directory", filepath.Join(directory, name))
	}
	if err := root.Rename(temporary, name); err != nil {
		return err
	}
	for _, below := range slices.Backward(slices.Sorted(maps.Keys(modes))) { // what is inside a directory comes before it
		if err := root.Chmod(path.Join(name, below), modes[below]); err != nil {
			return err
		}
	}
	return nil
}

// extract unpacks the archive under the name temporary. It answers the mode of each directory by its path
// below the one top entry: a directory gets it last, because it may forbid what the copy still has to do.
func extract(root *os.Root, temporary string, from io.Reader) (map[string]fs.FileMode, error) {
	archive := tar.NewReader(from)
	top := ""
	modes := map[string]fs.FileMode{}
	// place is where an entry goes, below the one top entry.
	place := func(name string) (string, error) {
		clean := path.Clean(name)
		first, below, _ := strings.Cut(clean, "/")
		if top == "" {
			top = first
		}
		if !filepath.IsLocal(clean) || first != top {
			return "", callerror.Errorf("invalid", "the archive of the deployment has the entry %q, which is not below its one top entry", name)
		}
		return below, nil
	}
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		below, err := place(header.Name)
		if err != nil {
			return nil, err
		}
		at := path.Join(temporary, below)
		mode := header.FileInfo().Mode().Perm()
		switch header.Typeflag {
		case tar.TypeDir:
			modes[below] = mode
			err = root.Mkdir(at, 0o700)
		case tar.TypeReg:
			err = extractFile(root, at, mode, archive)
		case tar.TypeSymlink:
			err = root.Symlink(header.Linkname, at)
		case tar.TypeLink:
			var old string
			if old, err = place(header.Linkname); err == nil {
				err = root.Link(path.Join(temporary, old), at)
			}
		default:
			err = callerror.Errorf("invalid", "%s is no file, directory or link, so it cannot be copied", header.Name)
		}
		if err != nil {
			return nil, err
		}
	}
	if top == "" {
		return nil, callerror.Errorf("invalid", "the archive of the deployment is empty")
	}
	_, err := io.Copy(io.Discard, from) // a copy that breaks off after the last entry has failed too
	return modes, err
}

func extractFile(root *os.Root, at string, mode fs.FileMode, content io.Reader) error {
	file, err := root.OpenFile(at, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, content)
	return errors.Join(err, file.Chmod(mode), file.Close())
}
