package bookmarkhtml

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestParsePreservesDocumentOrderAndFolderPath(t *testing.T) {
	source := `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<DL><p>
  <DT><H3>Root</H3>
  <DL><p>
    <DT><A HREF="https://one.example" ADD_DATE="100">One &amp; More</A>
    <DT><H3>Nested</H3>
    <DL><p>
      <DT><A HREF="https://two.example" ADD_DATE="200">Two</A>
    </DL><p>
  </DL><p>
  <DT><A HREF="https://three.example">Three</A>
</DL><p>`

	records, err := Parse(strings.NewReader(source))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("record count = %d, want 3", len(records))
	}
	if !reflect.DeepEqual(records[0].Path, []string{"Root"}) || records[0].Title != "One & More" {
		t.Fatalf("first record = %#v", records[0])
	}
	if !reflect.DeepEqual(records[1].Path, []string{"Root", "Nested"}) {
		t.Fatalf("second path = %v", records[1].Path)
	}
	if len(records[2].Path) != 0 {
		t.Fatalf("third path = %v, want root", records[2].Path)
	}
}

func TestWriteProducesImportableNestedBookmarkHTML(t *testing.T) {
	records := []ClassifiedRecord{
		{Record: Record{Title: "MCP & Tools", URL: "https://example.com/?a=1&b=2", AddDate: "100"}, CategoryPath: []string{"技术开发", "AI与智能体", "MCP生态"}},
		{Record: Record{Title: "Search", URL: "https://search.example"}, CategoryPath: []string{"工具箱", "搜索资源"}},
	}
	var output bytes.Buffer
	if err := Write(&output, "ReMarks 分类实验", records); err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	parsed, err := Parse(bytes.NewReader(output.Bytes()))
	if err != nil {
		t.Fatalf("parse written HTML: %v", err)
	}
	if len(parsed) != 2 {
		t.Fatalf("parsed count = %d", len(parsed))
	}
	if !reflect.DeepEqual(parsed[0].Path, []string{"ReMarks 分类实验", "技术开发", "AI与智能体", "MCP生态"}) {
		t.Fatalf("first path = %v", parsed[0].Path)
	}
	if parsed[0].Title != "MCP & Tools" || parsed[0].URL != "https://example.com/?a=1&b=2" {
		t.Fatalf("first record = %#v", parsed[0])
	}
}

func TestWriteOutputsExtendedMetadataAndRoundTripsFinalTitle(t *testing.T) {
	records := []ClassifiedRecord{
		{
			Record: Record{
				Title:   "Original title",
				URL:     `https://example.com/?a=1&b=2`,
				AddDate: `100&"`,
			},
			BookmarkTitle: "imgview <Pro> - 图片查看,免费 - 轻量 & 快速",
			VisibleTags:   []string{"图片查看", "免费"},
			Tags:          []string{"图片查看器", `Windows & "桌面"`, "免费"},
			Description:   `【功能】查看 <本地> 图片 & "漫画"`,
			CategoryPath:  []string{"🛠️ 工具箱", "媒体 & 处理", `图片"查看`},
			Provider:      "firecrawl & jina",
			ContentHash:   `abc"123&`,
		},
	}

	var output bytes.Buffer
	if err := Write(&output, "ReMarks 分类实验", records); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	written := output.String()

	wants := []string{
		`HREF="https://example.com/?a=1&amp;b=2"`,
		`ADD_DATE="100&amp;&#34;"`,
		`TAGS="图片查看器,Windows &amp; &#34;桌面&#34;,免费"`,
		`DATA-REMARKS-CATEGORY="🛠️ 工具箱/媒体 &amp; 处理/图片&#34;查看"`,
		`DATA-REMARKS-PROVIDER="firecrawl &amp; jina"`,
		`DATA-REMARKS-CONTENT-HASH="abc&#34;123&amp;"`,
		`>imgview &lt;Pro&gt; - 图片查看,免费 - 轻量 &amp; 快速</A>`,
		`<DD>【功能】查看 &lt;本地&gt; 图片 &amp; &#34;漫画&#34;</DD>`,
	}
	for _, want := range wants {
		if !strings.Contains(written, want) {
			t.Errorf("written HTML missing %q\n%s", want, written)
		}
	}

	parsed, err := Parse(strings.NewReader(written))
	if err != nil {
		t.Fatalf("parse written HTML: %v", err)
	}
	if len(parsed) != 1 {
		t.Fatalf("parsed count = %d, want 1", len(parsed))
	}
	if parsed[0].Title != records[0].BookmarkTitle {
		t.Errorf("round-tripped title = %q, want %q", parsed[0].Title, records[0].BookmarkTitle)
	}
	if parsed[0].URL != records[0].URL {
		t.Errorf("round-tripped URL = %q, want %q", parsed[0].URL, records[0].URL)
	}
	if parsed[0].AddDate != records[0].AddDate {
		t.Errorf("round-tripped add date = %q, want %q", parsed[0].AddDate, records[0].AddDate)
	}
}

func TestWriteOmitsEmptyExtendedMetadata(t *testing.T) {
	records := []ClassifiedRecord{
		{Record: Record{Title: "Original", URL: "https://example.com", AddDate: "100"}},
	}

	var output bytes.Buffer
	if err := Write(&output, "ReMarks", records); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	written := output.String()

	for _, unwanted := range []string{"TAGS=", "DATA-REMARKS-", "<DD>"} {
		if strings.Contains(written, unwanted) {
			t.Errorf("written HTML contains empty metadata %q\n%s", unwanted, written)
		}
	}
	parsed, err := Parse(strings.NewReader(written))
	if err != nil {
		t.Fatalf("parse written HTML: %v", err)
	}
	if len(parsed) != 1 || parsed[0].Title != "Original" || parsed[0].AddDate != "100" {
		t.Fatalf("round-tripped record = %#v", parsed)
	}
}
