package main

import (
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"bytes"

	"github.com/yuin/goldmark"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: site [build|serve]")
		return
	}

	switch os.Args[1] {
	case "build":
		build()
	case "serve":
		serve()
	default:
		fmt.Println("Unknown command:", os.Args[1])
	}
}

type Post_Info struct {
	Title              string
	Name               string
	Blurb              string
	Markdown_Path      string
	Preview_Image_Path string
}

type Post_Main struct {
	Posts []Post_Info
}

func generate_posts_infos() ([]Post_Info, error) {
	var posts []Post_Info

	err := filepath.WalkDir("posts", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() || filepath.Ext(path) != ".md" {
			return nil
		}

		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))

		posts = append(posts, Post_Info{
			Title:         name,
			Name:          name,
			Markdown_Path: path,
		})

		output := filepath.Join("public", strings.TrimSuffix(path, ".md")+".html")

		if err := os.MkdirAll(filepath.Dir(output), 0755); err != nil {
			return err
		}

		f, err := os.Create(output)
		if err != nil {
			return err
		}
		defer f.Close()

		input, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		return goldmark.Convert(input, f)
	})

	return posts, err
}

func build() error {
	fmt.Println("Building site...")

	main_index_path := filepath.Join("public", "index.html")

	main_index_file, err := os.Create(main_index_path)
	if err != nil {
		return err
	}
	defer main_index_file.Close()

	basic_template := template.Must(template.New("basic").Parse(basic_page))

	main_index_stuff := Basic_Page{
		Title: "Zea Lynn",
		Links: main_nav,
		Main:  main_body,
	}
	basic_template.Execute(main_index_file, main_index_stuff)

	posts_index_path := filepath.Join("public", "posts", "index.html")


	posts_infos, err := generate_posts_infos()
	if err != nil {
		return err
	}

	post_main_template := template.Must(template.New("post_link").Parse(`
	<nav>
	{{range .Posts}}
            <a href="{{ .Name }}" class="blog">
                <h1>{{ .Title }}</h1>
                <p>
		{{ .Blurb }}
                </p>
            </a>
	{{ end }}
	</nav>
	`))

	var buf bytes.Buffer
	err = post_main_template.Execute(&buf, posts_infos)
	if err != nil{
		return err
	}

	posts_index_stuff := Basic_Page{
		Title: "Posts",
		Links: []template.HTML{
			`<a href="/"><i class="fa-solid fa-home"></i></a>`,
		},
		Main: template.HTML(buf.String()),
	}
	
	posts_index_file, err := os.Create(posts_index_path)
	if err != nil {
		return err
	}
	defer posts_index_file.Close()
	basic_template.Execute(posts_index_file, posts_index_stuff)

	return nil
}

func serve() {
	fmt.Println("Starting server...")
}

type Basic_Page struct {
	Title string
	Links []template.HTML
	Main  template.HTML
}

const basic_page = `
<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>{{ .Title }}</title>
    <link rel="stylesheet" href="/style.css">
    <link rel="preconnect" href="https://fonts.googleapis.com">
    <link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
    <link href="https://fonts.googleapis.com/css2?family=Noto+Sans:wght@400;500;700&display=swap" rel="stylesheet">
    <link rel="stylesheet" href="https://cdnjs.cloudflare.com/ajax/libs/font-awesome/6.7.2/css/all.min.css">
</head>
<body>
    <header>
        <h1>{{ .Title }}</h1>
        <nav>
	{{ range .Links}}
		{{ .}}
	{{ end }}
        </nav>
    </header>
    <main> {{ .Main }} </main>
    <footer>
    </footer>
</body>
</html>
`

var main_nav = []template.HTML{
	`<a href="mailto:crawlers@zealynn.net"><i class="fa-solid fa-envelope"></i></a>`,
	`<a href="https://github.com/Zea-Lynn"><i class="fa-brands fa-github"></i></a>`,
	`<a href="https://instagram.com"><i class="fa-brands fa-instagram"></i></a>`,
	`<a href="https://twitter.com"><i class="fa-brands fa-x-twitter"></i></a>`,
}

const main_body = `
<nav>
    <a href="/posts" class="blog">
	<h1>Posts</h1>
	<p>
	</p>
    </a>

    <a href="https://arkosengineering.com/" class="cutout ht-15">
	<div>
	    <img src="Arkos Engineering Logo Icon Dark.png"/>
	</div>
	<h4><i class="fa-solid fa-up-right-from-square"></i></h4>
    </a>

    <a href="/cardz" class="cardz">
	<h1>Cardz</h1>
	<p>
	A project created in the goal of trying to learn japanese. 
	</p>
    </a>

    <a href="/resume.pdf" class="cutout resume">
	<div>
	    <h1>Resumé</h1>
	    <p>
	    </p>
	    <img src="resume.png" >
	</div>
	<h4><i class="fa-solid fa-file-pdf"></i></h4>
    </a>

    <a href="/cardz" class="toy">
	<h1>Libraries<br/>&<br/>Toy Projects</h1>
	<p>
	</p>
    </a>
</nav>
`
