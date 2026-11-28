package main

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/gohugoio/hugo-goldmark-extensions/extras"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/css"
	"github.com/chromedp/cdproto/page"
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
	Header             template.HTML
	Body               template.HTML
	Url                string
	Blurb              string
	Markdown_Path      string
	Preview_Image_Path string
}

type Post_Main struct {
	Posts []Post_Info
}

func generate_post_info_from_markdown(input text.Reader) (info Post_Info, err error) {
	markdown := goldmark.New(goldmark.WithExtensions(
		extension.Table,
		extension.TaskList,
		extension.Linkify,
		extension.Footnote,
		extension.DefinitionList,

		extras.New(extras.Config{
			Delete:      extras.DeleteConfig{Enable: true},
			Mark:        extras.MarkConfig{Enable: true},
			Subscript:   extras.SubscriptConfig{Enable: true},
			Superscript: extras.SuperscriptConfig{Enable: true},
		}),
	), goldmark.WithParserOptions(
		parser.WithAttribute(),
		parser.WithAutoHeadingID(),
	))
	post := markdown.Parser().Parse(input)
	var heading *ast.Heading

	err = ast.Walk(post, func(node ast.Node, entering bool) (status ast.WalkStatus, err error) {
		err = nil
		if !entering {
			status = ast.WalkContinue
		} else if h, ok := node.(*ast.Heading); ok && h.Level == 1 {
			heading = h
			status = ast.WalkStop
		}
		return status, err
	})

	var title_builder strings.Builder
	ast.Walk(heading, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			switch node := node.(type) {
			case *ast.Text:
				title_builder.Write(node.Value(input.Source()))
			case *ast.String:
				title_builder.Write(node.Value)
			}
		}
		return ast.WalkContinue, nil
	})
	info.Title = title_builder.String()

	var title_raw bytes.Buffer
	if heading != nil {
		markdown.Renderer().Render(&title_raw, input.Source(), heading)
		parent := heading.Parent()
		post.RemoveChild(parent, heading)
		info.Header = template.HTML(title_raw.String())
	}

	var body_raw bytes.Buffer
	markdown.Renderer().Render(&body_raw, input.Source(), post)
	info.Body = template.HTML(body_raw.String())

	return info, err
}

func generate_posts() ([]Post_Info, error) {
	var posts []Post_Info

	err := filepath.WalkDir("posts", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() || filepath.Ext(path) != ".md" {
			return nil
		}

		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))

		input, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		post, err := generate_post_info_from_markdown(text.NewReader(input))

		post.Markdown_Path = path
		post.Url = name
		post.Preview_Image_Path = name+".html"+".png"

		posts = append(posts, post)

		return nil
	})

	return posts, err
}

func copy_file(src string, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0644)
}

func devServer(dir string) http.Handler {
	root := http.Dir(dir)
	files := http.FileServer(root)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean("/" + r.URL.Path)

		if p != "/" && !strings.HasSuffix(r.URL.Path, "/") && path.Ext(p) == "" {
			f, err := root.Open(strings.TrimPrefix(p, "/") + ".html")
			if err == nil {
				info, statErr := f.Stat()
				f.Close()

				if statErr == nil && info.Mode().IsRegular() {
					clone := r.Clone(r.Context())
					u := *r.URL
					u.Path = p + ".html"
					clone.URL = &u
					files.ServeHTTP(w, clone)
					return
				}
			}
		}

		files.ServeHTTP(w, r)
	})
}

func create_page_preview_image_with_browser(path string, width int64, height int64) error {
	server := httptest.NewServer(devServer("public"))
	defer server.Close()
	fmt.Println(server.URL)

	opts := append(
		chromedp.DefaultExecAllocatorOptions[:], 
		chromedp.Flag("no-sandbox", true), 
	)

	allocCtx, cancel := chromedp.NewExecAllocator(
		context.Background(),
		opts...
/* 		chromedp.ExecPath("/usr/bin/brave-origin-nightly"), */
	)
	defer cancel()

	ctx, cancel := chromedp.NewContext(allocCtx)
	defer cancel()
	ctx, timeout := context.WithTimeout(ctx, 120*time.Second)
	defer timeout()

	fileURL, err := url.JoinPath(server.URL, strings.TrimPrefix(path, "public/"))
	println("blargle"+fileURL)
	_, err = chromedp.Run(ctx, chromedp.Navigate(fileURL))
	if err != nil{
		return err
	}

	err = chromedp.Do(ctx,
		chromedp.EmulateViewport(width, height),
	)
	if err != nil{
		return err
	}

	tree, err := chromedp.Call(ctx, page.GetFrameTree, cdp.Empty{})
	if err != nil{
		return err
	}

	sheet, err := chromedp.Call(ctx, css.CreateStyleSheet, css.CreateStyleSheetParams{
		FrameID: tree.FrameTree.Frame.ID,
	})
	if err != nil{
		return err
	}

	_, err = chromedp.Call(ctx, css.SetStyleSheetText, css.SetStyleSheetTextParams{
		StyleSheetID: sheet.StyleSheetID,
		Text: `
		html, body, main {
			background: transparent !important;
			background-color: transparent !important;
			height:650px !important;
			overflow:hidden !important;
		}
		body main article{
			border-radius:0em !important;
			height:650px !important;
			overflow:hidden !important;
		}
		*, *::before, *::after {
			animation: none !important;
			transition: none !important;
			transition-duration: 0s !important;
			transition-delay: 0s !important;
			scroll-behavior: auto !important;
			caret-color: transparent !important;
		}
		`,
	})
	if err != nil {
		return err
	}

	type rgba struct {
	    R int64   `json:"r"`
	    G int64   `json:"g"`
	    B int64   `json:"b"`
	    A float64 `json:"a"`
	}

	type backgroundParams struct {
	    Color *rgba `json:"color"`
	}

	cmd := cdp.Command[backgroundParams, cdp.Empty]{
	    Method: "Emulation.setDefaultBackgroundColorOverride",
	}

	_, err = chromedp.Call(ctx, cmd, backgroundParams{
	    Color: &rgba{R: 0, G: 0, B: 0, A: 0},
	})
	if err != nil{
		return err
	}

	png, err := chromedp.Run(ctx, chromedp.Screenshot(chromedp.CSS("main")))
	if err != nil {
		return err
	}

	return os.WriteFile(path+".png", png, 0644)
}

func generate_resume_stuff() {
	err := os.MkdirAll("public", 0755)
	if err != nil {
		log.Println(err.Error)
	}

	cmd := exec.Command(
		"pdftoppm", "-png", "-singlefile",
		"-f", "1",
		"-l", "1",
		"-r", "90",
		"assets/resume.pdf",
		"-o", "public/resume",
	)

	out, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("pdftoppm: %w\n%s\n", err, out)
	}

	err = copy_file("assets/resume.pdf", "public/resume.pdf")
	if err != nil {
		log.Println(err.Error())
	}
}

func build() error {
	fmt.Println("Building site...")

	generate_resume_stuff()
	copy_file("assets/style.css", "public/style.css")

	main_index_path := filepath.Join("public", "index.html")
	main_index_file, err := os.Create(main_index_path)
	if err != nil {
		return err
	}
	defer main_index_file.Close()

	basic_template := template.Must(template.New("basic").Parse(basic_page))

	main_index_stuff := Basic_Page{
		Title:  "Zea Lynn",
		Header: "<h1>Zea Lynn</h1>",
		Links:  main_nav,
		Main:   main_body,
		Class:  "",
	}
	err = basic_template.Execute(main_index_file, main_index_stuff)
	if err != nil {
		log.Fatalln(err.Error())
	}

	article_template := template.Must(template.New("article").Parse(`
	<article>
	{{ .Content }}
	</article>
	`))

	about_input, err := os.ReadFile("about.md")
	if err != nil {
		log.Fatalln(err.Error())
	}
	about_post, err := generate_post_info_from_markdown(text.NewReader(about_input))
	var about_buf bytes.Buffer
	err = article_template.Execute(&about_buf, struct{ Content template.HTML }{Content: about_post.Body})
	if err != nil {
		log.Fatalln(err.Error())
	}
	about_stuff := Basic_Page{
		Title:  about_post.Title,
		Header: about_post.Header,
		Links:  nil,
		Main:   template.HTML(about_buf.String()),
		Class:  "about",
	}

	about_path := filepath.Join("public", "about.html")
	about_file, err := os.Create(about_path)
	if err != nil {
		log.Fatalln(err.Error())
	}
	basic_template.Execute(about_file, about_stuff)
	log.Println("finished about file.")
	println(about_post.Preview_Image_Path)
	err = create_page_preview_image_with_browser(about_path, 320, 500)
	if err != nil {
		log.Println(err.Error())
	}

	posts_path := filepath.Join("public", "posts")
	posts_infos, err := generate_posts()
	for _, post := range posts_infos {
		post_path := filepath.Join(posts_path, strings.TrimSuffix(post.Url, ".md")+".html")

		if err := os.MkdirAll(filepath.Dir(post_path), 0755); err != nil {
			return err
		}

		post_file, err := os.Create(post_path)
		fmt.Println(post_path)
		if err != nil {
			return err
		}
		defer post_file.Close()

		var article_buf bytes.Buffer
		err = article_template.Execute(&article_buf, struct{ Content template.HTML }{Content: post.Body})
		if err != nil {
			log.Fatal(err.Error())
		}

		post_stuff := Basic_Page{
			Title:  post.Title,
			Header: post.Header,
			Links:  nil,
			Main:   template.HTML(article_buf.String()),
			Class:  "post",
		}

		basic_template.Execute(post_file, post_stuff)
		err = create_page_preview_image_with_browser(post_path, 320, 500)
		if err != nil {
			log.Println(err.Error())
		}
	}

	posts_index_path := filepath.Join(posts_path, "index.html")
	if err != nil {
		return err
	}
	post_main_template := template.Must(template.New("post_link").Parse(`
	<nav>
	{{range .Posts}}
            <a href="{{ .Url }}" class="blog full">
		<div>
			{{ .Header }}
			<p>
			{{ .Blurb }}
			</p>
		</div>
		<img class="dance" src="{{ .Preview_Image_Path}}"/>
            </a>
	{{ end }}
	</nav>
	`))
	var buf bytes.Buffer
	err = post_main_template.Execute(&buf, Post_Main{Posts: posts_infos})
	if err != nil {
		log.Println(err.Error())
		return err
	}
	posts_index_stuff := Basic_Page{
		Title:  "Posts",
		Header: template.HTML("<h1>Posts</h1>"),
		Links:  []template.HTML{},
		Main:   template.HTML(buf.String()),
		Class:  "posts",
	}
	if err := os.MkdirAll(filepath.Dir(posts_index_path), 0755); err != nil {
		log.Print(err.Error())
		return err
	}
	posts_index_file, err := os.Create(posts_index_path)
	if err != nil {
		return err
	}
	defer posts_index_file.Close()
	err = basic_template.Execute(posts_index_file, posts_index_stuff)
	if err != nil {
		return err
	}

	err = create_page_preview_image_with_browser("public/posts", 700, 500)
	if err != nil {
		return err
	}

	copy_file("assets/Arkos Engineering Logo Icon Dark.png", "public/Arkos Engineering Logo Icon Dark.png")

	return nil
}

func serve() {
	fmt.Println("Starting server...")
}

type Basic_Page struct {
	Title  string
	Header template.HTML
	Links  []template.HTML
	Main   template.HTML
	Class  string
}

const basic_page = `
<!DOCTYPE html>
<html lang="en" class="{{ .Class }}">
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
		{{ .Header }}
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

var main_nav = []template.HTML{}

const main_body = `
<nav>
	<div class="half grid">
	    <a href="mailto:crawlers@zealynn.net" class="email quarter icon">
		<i class="fa-solid fa-envelope"></i>
	    </a>
	    <a href="https://github.com/Zea-Lynn" class="github quarter icon">
		<i class="fa-brands fa-github"></i>
	    </a>
	    <!-- <a href="https://instagram.com" class="insta quarter icon">
		<i class="fa-brands fa-instagram"></i>
	    </a> -->
	    <!-- <a href="https://twitter.com" class="twitter quarter icon">
		<i class="fa-brands fa-x-twitter"></i>
	    </a> -->
	</div>

    <a href="https://arkosengineering.com/" class="cutout half ht-15">
	<div>
	    <img src="Arkos Engineering Logo Icon Dark.png"/>
	</div>
	<h4><i class="fa-solid fa-up-right-from-square"></i></h4>
    </a>

    <a href="/about" class="about vsplit">
	<h1>About</h1>
	<img class="dance" src="about.html.png"/>
    </a>

    <a href="/posts" class="blog vsplit">
	<h1>Posts</h1>
	<p>
	</p>
	<img class="dance" src="posts.png"/>
    </a>

    <!-- <a href="/cardz" class="cardz">
	<h1>Cardz</h1>
	<p>
	A project created in the goal of trying to learn japanese. 
	</p>
    </a> -->

    <!-- <a href="/cardz" class="toy">
	<h1>Libraries<br/>&<br/>Toy Projects</h1>
	<p>
	</p>
    </a> -->

    <a href="/resume.pdf" class="cutout resume">
	<div>
	    <h1>Resumé</h1>
	    <p>
	    </p>
	    <img class="dance" src="resume.png"/>
	</div>
	<h4><i class="fa-solid fa-file-pdf"></i></h4>
    </a>

</nav>
`
