package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"

	"github.com/waangzh/re-bookmarks/backend/internal/classifier"
	"github.com/waangzh/re-bookmarks/backend/internal/domain"
	"github.com/waangzh/re-bookmarks/backend/internal/hierarchy"
)

type sampleRow struct {
	ID       string           `json:"id"`
	Title    string           `json:"title"`
	URL      string           `json:"url"`
	Input    classifier.Input `json:"input"`
	Evidence domain.Evidence  `json:"evidence"`
}

type modelRow struct {
	ID           string   `json:"id"`
	CategoryPath []string `json:"categoryPath"`
	Confidence   float64  `json:"confidence"`
	Reason       string   `json:"reason,omitempty"`
	Error        string   `json:"error,omitempty"`
}

type modelFile struct {
	Label string
	Path  string
}

type modelFiles []modelFile

func (m *modelFiles) String() string {
	parts := make([]string, 0, len(*m))
	for _, item := range *m {
		parts = append(parts, item.Label+"="+item.Path)
	}
	return strings.Join(parts, ",")
}

func (m *modelFiles) Set(value string) error {
	label, path, ok := strings.Cut(value, "=")
	if !ok || strings.TrimSpace(label) == "" || strings.TrimSpace(path) == "" {
		return errors.New("-model must be label=path")
	}
	*m = append(*m, modelFile{Label: strings.TrimSpace(label), Path: strings.TrimSpace(path)})
	return nil
}

type modelPrediction struct {
	Label        string   `json:"label"`
	CategoryPath []string `json:"categoryPath"`
	Confidence   float64  `json:"confidence"`
	Reason       string   `json:"reason,omitempty"`
	Error        string   `json:"error,omitempty"`
}

type reviewItem struct {
	ID           string            `json:"id"`
	Title        string            `json:"title"`
	URL          string            `json:"url"`
	Domain       string            `json:"domain"`
	OriginalPath string            `json:"originalPath"`
	Evidence     domain.Evidence   `json:"evidence"`
	Predictions  []modelPrediction `json:"predictions"`
}

type pageData struct {
	SchemaVersion int          `json:"schemaVersion"`
	DatasetID     string       `json:"datasetId"`
	Seed          string       `json:"seed"`
	Items         []reviewItem `json:"items"`
	Hierarchy     [][]string   `json:"hierarchy"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "review generator failed:", err)
		os.Exit(1)
	}
}

func run() error {
	var models modelFiles
	samplePath := flag.String("sample", "", "benchmark sample JSONL")
	hierarchyPath := flag.String("hierarchy", "", "classification hierarchy Markdown")
	outputPath := flag.String("output", "", "standalone HTML output")
	seed := flag.String("seed", "", "benchmark sample seed")
	datasetID := flag.String("dataset-id", "remarks-manual-review-50-v1", "local storage dataset identifier")
	flag.Var(&models, "model", "model suggestion as label=JSONL path; repeat for multiple models")
	flag.Parse()
	for name, value := range map[string]string{"sample": *samplePath, "hierarchy": *hierarchyPath, "output": *outputPath} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("-%s is required", name)
		}
	}
	if len(models) == 0 {
		return errors.New("at least one -model is required")
	}

	samples, err := readJSONLines[sampleRow](*samplePath)
	if err != nil {
		return err
	}
	paths, err := readHierarchy(*hierarchyPath)
	if err != nil {
		return err
	}
	validLeaves := make(map[string]struct{})
	for _, path := range paths {
		validLeaves[pathKey(path)] = struct{}{}
	}
	predictions := make(map[string][]modelPrediction, len(samples))
	for _, model := range models {
		rows, err := readJSONLines[modelRow](model.Path)
		if err != nil {
			return fmt.Errorf("read %s: %w", model.Label, err)
		}
		for _, row := range rows {
			errorText := row.Error
			if errorText == "" {
				if _, ok := validLeaves[pathKey(row.CategoryPath)]; !ok {
					errorText = "旧分类层级路径，不能在当前目录基准中直接采用"
				}
			}
			predictions[row.ID] = append(predictions[row.ID], modelPrediction{
				Label: model.Label, CategoryPath: row.CategoryPath, Confidence: row.Confidence, Reason: row.Reason, Error: errorText,
			})
		}
	}
	items := make([]reviewItem, 0, len(samples))
	for _, sample := range samples {
		items = append(items, reviewItem{
			ID: sample.ID, Title: sample.Title, URL: sample.URL, Domain: sample.Input.Domain,
			OriginalPath: sample.Input.Path, Evidence: sample.Evidence, Predictions: predictions[sample.ID],
		})
	}
	data := pageData{SchemaVersion: 1, DatasetID: *datasetID, Seed: *seed, Items: items, Hierarchy: paths}
	encoded, err := json.Marshal(data)
	if err != nil {
		return err
	}
	payload := base64.StdEncoding.EncodeToString(encoded)
	if err := os.MkdirAll(filepath.Dir(*outputPath), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(*outputPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	tmpl, err := template.New("review").Parse(reviewHTML)
	if err != nil {
		return err
	}
	return tmpl.Execute(file, map[string]string{"Payload": payload})
}

func readJSONLines[T any](path string) ([]T, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var rows []T
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == "" {
			continue
		}
		var row T
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, scanner.Err()
}

func readHierarchy(path string) ([][]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return hierarchy.ParseMarkdownTree(file)
}

func pathKey(path []string) string { return strings.Join(path, "\x00") }

const reviewHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>书签人工归类 · 50 条基准集</title>
<style>
:root{color-scheme:light;--bg:#f4f6f5;--surface:#fff;--surface-2:#f7f8f7;--ink:#1d2321;--muted:#68716d;--line:#d9dfdc;--line-strong:#b9c3be;--accent:#08775f;--accent-strong:#05604d;--accent-soft:#e4f3ee;--warning:#9a6500;--warning-soft:#fff3d4;--danger:#ad3e3e;--danger-soft:#fdeaea;--focus:#1684d8;--radius:6px;--header:68px;--statusbar:46px;--sidebar:354px;font-family:"Segoe UI","Microsoft YaHei UI","Microsoft YaHei",sans-serif;font-size:15px;line-height:1.5;letter-spacing:0}
*{box-sizing:border-box}html,body{height:100%;min-height:0;margin:0;background:var(--bg);color:var(--ink)}button,input,select,textarea{font:inherit;letter-spacing:0}button,select,input,textarea,a{outline:none}button:focus-visible,select:focus-visible,input:focus-visible,textarea:focus-visible,a:focus-visible{box-shadow:0 0 0 3px rgba(22,132,216,.22);border-color:var(--focus)!important}::selection{background:#bde9da;color:#10241d}
body{overflow:hidden}.topbar{height:var(--header);display:flex;align-items:center;gap:18px;padding:0 22px;border-bottom:1px solid var(--line);background:var(--surface);position:relative;z-index:3;flex:none}.brand{min-width:245px}.brand h1{font-size:18px;line-height:1.25;margin:0;font-weight:700}.brand p{margin:3px 0 0;color:var(--muted);font-size:12px}.progress-wrap{display:flex;align-items:center;gap:12px;min-width:230px;flex:1}.progress-track{height:7px;background:#e7ebe9;border-radius:4px;overflow:hidden;flex:1;max-width:360px}.progress-fill{height:100%;background:var(--accent);width:100%;transform:scaleX(0);transform-origin:left;transition:transform .2s ease}.progress-text{font-variant-numeric:tabular-nums;font-size:13px;color:var(--muted);white-space:nowrap}.actions{display:flex;gap:8px}.btn{height:36px;border:1px solid var(--line-strong);background:var(--surface);color:var(--ink);padding:0 13px;border-radius:var(--radius);cursor:pointer;font-weight:600;font-size:13px}.btn:hover{background:var(--surface-2)}.btn:active{transform:translateY(1px)}.btn.primary{background:var(--accent);border-color:var(--accent);color:white}.btn.primary:hover{background:var(--accent-strong)}.btn.danger{color:var(--danger)}.btn:disabled{opacity:.45;cursor:not-allowed;transform:none}
.app{height:calc(100% - var(--header));min-height:0;display:grid;grid-template-columns:var(--sidebar) minmax(0,1fr)}.sidebar{border-right:1px solid var(--line);background:var(--surface);display:flex;flex-direction:column;min-width:0;min-height:0}.sidebar-tools{padding:14px;border-bottom:1px solid var(--line);display:grid;gap:10px;flex:none}.search{width:100%;height:38px;border:1px solid var(--line-strong);border-radius:var(--radius);padding:0 11px;background:#fff;color:var(--ink)}.segments{display:grid;grid-template-columns:repeat(4,1fr);gap:4px;background:var(--surface-2);padding:3px;border-radius:var(--radius)}.segment{height:30px;border:0;background:transparent;border-radius:4px;color:var(--muted);font-size:12px;cursor:pointer}.segment.active{background:#fff;color:var(--ink);font-weight:700;box-shadow:0 1px 4px rgba(20,32,27,.1)}.queue{min-height:0;flex:1;overflow-y:scroll;overflow-x:hidden;scrollbar-color:#7d8983 #edf1ef;scrollbar-width:auto}.queue-item{width:100%;text-align:left;border:0;border-bottom:1px solid #edf0ee;background:#fff;padding:12px 14px;cursor:pointer;display:grid;grid-template-columns:30px minmax(0,1fr) 9px;gap:9px;align-items:start}.queue-item:hover{background:#f8faf9}.queue-item.active{background:var(--accent-soft)}.queue-num{font-size:12px;color:var(--muted);font-variant-numeric:tabular-nums;padding-top:2px}.queue-title{font-size:13px;font-weight:650;line-height:1.35;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}.queue-path{font-size:11px;color:var(--muted);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;margin-top:5px}.dot{width:8px;height:8px;border-radius:50%;background:#c8cfcb;margin-top:5px}.dot.done{background:var(--accent)}.dot.disputed{background:#d59a20}.empty{padding:36px 20px;text-align:center;color:var(--muted);font-size:13px}
.main{min-width:0;min-height:0;overflow-y:scroll;overflow-x:hidden;scrollbar-color:#7d8983 #edf1ef;scrollbar-width:auto}.main-inner{max-width:1180px;margin:0 auto;padding:22px 26px 28px;min-height:100%}.record-head{display:flex;align-items:flex-start;justify-content:space-between;gap:24px;padding-bottom:18px;border-bottom:1px solid var(--line)}.record-title{font-size:21px;line-height:1.35;margin:0;font-weight:720;overflow-wrap:anywhere}.record-meta{display:flex;gap:10px;flex-wrap:wrap;margin-top:9px;color:var(--muted);font-size:12px}.record-meta a{color:var(--accent);text-decoration:underline;text-underline-offset:3px}.position{font-size:12px;color:var(--muted);font-variant-numeric:tabular-nums;white-space:nowrap;padding-top:4px}.section{padding:20px 0;border-bottom:1px solid var(--line)}.section h2{font-size:14px;margin:0 0 12px;font-weight:750}.evidence-grid{display:grid;grid-template-columns:minmax(0,1.4fr) minmax(260px,.6fr);gap:18px}.evidence-copy{font-size:14px;line-height:1.7;white-space:pre-wrap;overflow-wrap:anywhere;margin:0;color:#303835}.evidence-facts{display:grid;gap:8px}.fact{display:grid;grid-template-columns:84px minmax(0,1fr);gap:10px;font-size:12px}.fact dt{color:var(--muted)}.fact dd{margin:0;overflow-wrap:anywhere}.raw-details{margin-top:13px}.raw-details summary{cursor:pointer;color:var(--accent);font-size:12px}.raw-content{margin:10px 0 0;background:#f5f7f6;border:1px solid var(--line);padding:13px;border-radius:var(--radius);max-height:260px;overflow:auto;white-space:pre-wrap;font-family:ui-monospace,SFMono-Regular,Consolas,monospace;font-size:11px;line-height:1.6;color:#414a46}
.predictions{border:1px solid var(--line);border-radius:var(--radius);overflow:hidden}.prediction{display:grid;grid-template-columns:132px minmax(0,1fr) 74px 76px;gap:12px;align-items:center;padding:10px 12px;border-bottom:1px solid var(--line);background:#fff}.prediction:last-child{border-bottom:0}.model{font-size:12px;font-weight:750}.model-path{font-size:13px;overflow-wrap:anywhere}.confidence{font-size:12px;font-variant-numeric:tabular-nums;text-align:right;color:var(--muted)}.use-prediction{height:30px;border:1px solid var(--line-strong);border-radius:4px;background:#fff;cursor:pointer;font-size:12px}.use-prediction:hover{border-color:var(--accent);color:var(--accent)}.prediction.failed{background:#fafafa;color:var(--muted)}.prediction.failed .model-path{font-style:italic}.split-title{display:flex;align-items:center;justify-content:space-between;gap:16px;margin-bottom:12px}.current-path{font-size:12px;color:var(--accent);font-weight:650;text-align:right;overflow-wrap:anywhere}.selectors{display:grid;grid-template-columns:repeat(4,minmax(140px,1fr));gap:10px}.field label{display:block;font-size:11px;color:var(--muted);margin:0 0 5px}.field select,.notes{width:100%;border:1px solid var(--line-strong);border-radius:var(--radius);background:#fff;color:var(--ink)}.field select{height:40px;padding:0 10px}.field select:disabled{background:#f1f3f2;color:#9aa19d}.notes{margin-top:12px;min-height:74px;padding:10px 11px;resize:vertical;line-height:1.5}.validation{min-height:20px;margin-top:9px;font-size:12px;color:var(--warning)}.validation.ok{color:var(--accent)}.review-actions{display:flex;align-items:center;justify-content:space-between;gap:12px;margin-top:14px}.nav-actions,.confirm-actions{display:flex;gap:8px}.defer-button{border-color:#c98c28;color:#865c00}.defer-button:hover{background:#fff5dc}.statusbar{display:none}.status-message{white-space:nowrap;overflow:hidden;text-overflow:ellipsis}.saved{color:var(--accent)}
@media(max-width:900px){html,body{max-width:100%;overflow-x:hidden}body{overflow-y:auto}.topbar{height:auto;min-height:var(--header);padding:12px 14px;flex-wrap:wrap;overflow:hidden}.brand{min-width:0;flex:1}.progress-wrap{order:3;flex-basis:100%;min-width:0;overflow:hidden}.progress-track{min-width:72px}.actions{margin-left:auto}.app{height:auto;display:block;max-width:100%;overflow:hidden}.sidebar{border-right:0;border-bottom:1px solid var(--line);height:330px;overflow:hidden}.queue{overflow-x:hidden}.queue-item{overflow:hidden}.queue-title{overflow-wrap:anywhere}.main{overflow:visible;max-width:100%}.main-inner{padding:18px 14px 28px;max-width:100%;overflow:hidden}.record-head{gap:12px}.record-title{font-size:18px}.evidence-grid{grid-template-columns:1fr}.prediction{grid-template-columns:96px minmax(0,1fr) 58px}.use-prediction{grid-column:2/4;width:max-content}.selectors{grid-template-columns:1fr 1fr}.statusbar{padding:0 14px}}
@media(max-width:540px){.brand{flex-basis:100%}.actions{width:100%;display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr);gap:8px;margin-left:0}.actions .btn{width:100%;min-width:0;padding:0 7px;font-size:0}.actions .btn::after{font-size:13px}.actions #importButton::after{content:"导入"}.actions #exportButton::after{content:"导出"}.progress-wrap{width:100%;flex:none}.progress-text{display:none}.queue-item>span:nth-child(2){min-width:0;overflow:hidden}.queue-title{max-width:100%;word-break:break-all}.segments{grid-template-columns:repeat(2,1fr)}.selectors{grid-template-columns:1fr}.prediction{grid-template-columns:82px minmax(0,1fr)}.confidence{grid-column:1;text-align:left}.use-prediction{grid-column:2}.record-head{display:block}.position{margin-top:8px}.review-actions{align-items:stretch;flex-direction:column}.nav-actions,.confirm-actions{display:grid;grid-template-columns:1fr 1fr}.confirm-actions .primary{grid-column:1/3}.statusbar{}}
</style>
</head>
<body>
<header class="topbar">
  <div class="brand"><h1>书签人工归类</h1><p>50 条模型对比基准集</p></div>
  <div class="progress-wrap"><div class="progress-track"><div class="progress-fill" id="progressFill"></div></div><span class="progress-text" id="progressText">0 / 50</span></div>
  <div class="actions"><button class="btn" id="importButton" type="button">导入进度</button><button class="btn primary" id="exportButton" type="button">导出标注</button><input type="file" id="importFile" accept="application/json,.json" hidden></div>
</header>
<div class="app">
  <aside class="sidebar">
    <div class="sidebar-tools">
      <input class="search" id="searchInput" type="search" placeholder="搜索标题、域名或路径">
      <div class="segments" id="segments"><button class="segment active" data-filter="all">全部</button><button class="segment" data-filter="pending">未标注</button><button class="segment" data-filter="disputed">有分歧</button><button class="segment" data-filter="done">已完成</button></div>
    </div>
    <div class="queue" id="queue"></div>
  </aside>
  <main class="main">
    <div class="main-inner" id="detail"></div>
  </main>
</div>
<div class="statusbar"><span class="status-message" id="statusMessage">选择一个最终叶子目录后确认。</span><span id="saveState">本地自动保存</span></div>
<script>
const DATA=JSON.parse(new TextDecoder().decode(Uint8Array.from(atob('{{.Payload}}'),c=>c.charCodeAt(0))));
const STORAGE_KEY='remarks-review:'+DATA.datasetId;
const state={index:0,filter:'all',query:'',annotations:{},visible:[]};
const modelOrder=DATA.items[0]?.predictions.map(p=>p.label)||[];
const children=new Map(),leafSet=new Set();
for(const path of DATA.hierarchy){for(let i=0;i<path.length;i++){const parent=path.slice(0,i).join('\u0000');if(!children.has(parent))children.set(parent,[]);if(!children.get(parent).includes(path[i]))children.get(parent).push(path[i]);}}
for(const path of DATA.hierarchy){if(!children.has(path.join('\u0000')))leafSet.add(path.join('\u0000'));}
function blankAnnotation(){return{categoryPath:[],notes:'',confirmedAt:null};}
function sanitizeAnnotation(raw){const a={categoryPath:Array.isArray(raw?.categoryPath)?raw.categoryPath:[],notes:String(raw?.notes||''),confirmedAt:raw?.confirmedAt||null};if(!a.categoryPath.length)return a;const valid=a.categoryPath.every((part,index)=>(children.get(a.categoryPath.slice(0,index).join('\u0000'))||[]).includes(part));if(!valid){const oldPath=a.categoryPath.join(' / ');a.categoryPath=[];a.confirmedAt=null;a.notes=['旧目录待重新选择（原：'+oldPath+'）',a.notes].filter(Boolean).join('\n');}else if(!leafSet.has(a.categoryPath.join('\u0000')))a.confirmedAt=null;return a;}
function load(){try{const saved=JSON.parse(localStorage.getItem(STORAGE_KEY));if(saved?.schemaVersion===1&&saved?.annotations)state.annotations=saved.annotations;}catch{}let migrated=false;for(const item of DATA.items){const raw=state.annotations[item.id]||blankAnnotation(),clean=sanitizeAnnotation(raw);if(JSON.stringify(raw)!==JSON.stringify(clean))migrated=true;state.annotations[item.id]=clean;}if(migrated)persist('旧目录需重新选择');}
function persist(message='已自动保存'){localStorage.setItem(STORAGE_KEY,JSON.stringify({schemaVersion:1,datasetId:DATA.datasetId,seed:DATA.seed,updatedAt:new Date().toISOString(),annotations:state.annotations}));const el=document.getElementById('saveState');el.textContent=message;el.className='saved';setTimeout(()=>{el.textContent='本地自动保存';el.className='';},1100);updateProgress();}
function annotation(item){return state.annotations[item.id]||blankAnnotation();}
function pathText(path){return path?.length?path.join(' / '):'未选择';}
function isDone(item){const a=annotation(item);return Boolean(a.confirmedAt&&leafSet.has(a.categoryPath.join('\u0000')));}
function distinctPredictions(item){return new Set(item.predictions.filter(p=>!p.error&&p.categoryPath?.length).map(p=>p.categoryPath.join('\u0000'))).size;}
function applyFilter(){const q=state.query.trim().toLowerCase();state.visible=DATA.items.map((item,index)=>({item,index})).filter(({item})=>{const hay=[item.title,item.domain,item.url,pathText(annotation(item).categoryPath),...item.predictions.map(p=>pathText(p.categoryPath))].join(' ').toLowerCase();if(q&&!hay.includes(q))return false;if(state.filter==='pending')return!isDone(item);if(state.filter==='done')return isDone(item);if(state.filter==='disputed')return distinctPredictions(item)>1;return true;});if(!state.visible.some(v=>v.index===state.index)&&state.visible.length)state.index=state.visible[0].index;renderQueue();renderDetail();}
function updateProgress(){const done=DATA.items.filter(isDone).length;document.getElementById('progressFill').style.transform='scaleX('+(done/DATA.items.length)+')';document.getElementById('progressText').textContent=done+' / '+DATA.items.length;document.getElementById('exportButton').textContent=done===DATA.items.length?'导出完整标注':'导出标注 '+done+'/'+DATA.items.length;}
function renderQueue(){const root=document.getElementById('queue');if(!state.visible.length){root.innerHTML='<div class="empty">没有符合当前筛选的书签</div>';return;}root.innerHTML=state.visible.map(({item,index})=>{const done=isDone(item),disputed=distinctPredictions(item)>1;return '<button class="queue-item '+(index===state.index?'active':'')+'" data-index="'+index+'"><span class="queue-num">'+String(index+1).padStart(2,'0')+'</span><span><span class="queue-title">'+escapeHTML(item.title)+'</span><span class="queue-path">'+escapeHTML(pathText(annotation(item).categoryPath))+'</span></span><span class="dot '+(done?'done':disputed?'disputed':'')+'"></span></button>';}).join('');root.querySelectorAll('.queue-item').forEach(btn=>btn.addEventListener('click',()=>{state.index=Number(btn.dataset.index);renderQueue();renderDetail();document.querySelector('.main').scrollTop=0;}));}
function optionsFor(parent,value){const opts=children.get(parent.join('\u0000'))||[];return '<option value="">请选择</option>'+opts.map(v=>'<option '+(v===value?'selected':'')+' value="'+escapeAttr(v)+'">'+escapeHTML(v)+'</option>').join('');}
function renderSelectors(path){let html='';for(let level=0;level<4;level++){const parent=path.slice(0,level),value=path[level]||'',opts=children.get(parent.join('\u0000'))||[];const disabled=level>0&&!path[level-1]||!opts.length;html+='<div class="field"><label>'+(level+1)+' 级目录</label><select data-level="'+level+'" '+(disabled?'disabled':'')+'>'+optionsFor(parent,value)+'</select></div>';}return html;}
function evidenceText(item){return item.evidence.description||item.evidence.searchDescription||item.input?.metadata?.description||'当前没有简短描述，请展开正文核对。';}
function modelLabel(label){const names={'Gemini 3.8 Flash':'Gemini 3.8 Flash','DeepSeek V4.1 Flash':'DeepSeek V4.1','MiniMax M3':'MiniMax M3','Qwen 3.7 Plus':'Qwen 3.7','TypeSafe Jev 1.13':'TypeSafe Jev'};return names[label]||label;}
function renderDetail(){const item=DATA.items[state.index];if(!item)return;const a=annotation(item);const predictions=item.predictions.map((p,i)=>{const usable=!p.error&&p.categoryPath?.length;return '<div class="prediction '+(usable?'':'failed')+'"><span class="model">'+escapeHTML(modelLabel(p.label))+'</span><span class="model-path">'+escapeHTML(usable?pathText(p.categoryPath):'暂缓或未形成合法叶子')+'</span><span class="confidence">'+(p.confidence?Math.round(p.confidence*100)+'%':'—')+'</span><button class="use-prediction" data-prediction="'+i+'" '+(usable?'':'disabled')+'>采用</button></div>';}).join('');document.getElementById('detail').innerHTML='<div class="record-head"><div><h1 class="record-title">'+escapeHTML(item.title)+'</h1><div class="record-meta"><span>'+escapeHTML(item.domain||'未知域名')+'</span><span>原路径：'+escapeHTML(item.originalPath||'无')+'</span><a href="'+escapeAttr(item.url)+'" target="_blank" rel="noreferrer">打开网页</a></div></div><div class="position">第 '+(state.index+1)+' / '+DATA.items.length+' 条</div></div><section class="section"><h2>网页证据</h2><div class="evidence-grid"><div><p class="evidence-copy">'+escapeHTML(evidenceText(item))+'</p><details class="raw-details"><summary>查看抓取正文</summary><pre class="raw-content">'+escapeHTML((item.evidence.content||item.evidence.excerpt||'无正文').slice(0,18000))+'</pre></details></div><dl class="evidence-facts"><div class="fact"><dt>页面标题</dt><dd>'+escapeHTML(item.evidence.title||'—')+'</dd></div><div class="fact"><dt>抓取来源</dt><dd>'+escapeHTML(item.evidence.provider||'—')+'</dd></div><div class="fact"><dt>最终地址</dt><dd>'+escapeHTML(item.evidence.finalUrl||item.url)+'</dd></div><div class="fact"><dt>内容哈希</dt><dd>'+escapeHTML(item.evidence.contentHash||'—')+'</dd></div></dl></div></section><section class="section"><h2>模型建议</h2><div class="predictions">'+predictions+'</div></section><section class="section"><div class="split-title"><h2>人工最终目录</h2><div class="current-path">'+escapeHTML(pathText(a.categoryPath))+'</div></div><div class="selectors">'+renderSelectors(a.categoryPath)+'</div><textarea class="notes" id="notes" placeholder="可选备注：记录边界理由或需要后续调整的目录">'+escapeHTML(a.notes||'')+'</textarea><div class="validation '+(leafSet.has(a.categoryPath.join('\u0000'))?'ok':'')+'" id="validation">'+(leafSet.has(a.categoryPath.join('\u0000'))?'已选择合法叶子目录':'继续选择，直到最终叶子目录')+'</div><div class="review-actions"><div class="nav-actions"><button class="btn" id="previousButton" '+(state.index===0?'disabled':'')+'>上一条</button><button class="btn" id="nextButton" '+(state.index===DATA.items.length-1?'disabled':'')+'>下一条</button></div><div class="confirm-actions"><button class="btn danger" id="clearButton">清除本条</button><button class="btn primary" id="confirmButton" '+(leafSet.has(a.categoryPath.join('\u0000'))?'':'disabled')+'>确认并到下一条</button></div></div></section>';bindDetail(item);}
function bindDetail(item){document.querySelectorAll('select[data-level]').forEach(select=>select.addEventListener('change',()=>{const level=Number(select.dataset.level),a=annotation(item);a.categoryPath=a.categoryPath.slice(0,level);if(select.value)a.categoryPath.push(select.value);a.confirmedAt=null;persist();renderDetail();renderQueue();}));document.querySelectorAll('.use-prediction').forEach(btn=>btn.addEventListener('click',()=>{const p=item.predictions[Number(btn.dataset.prediction)],a=annotation(item);a.categoryPath=[...p.categoryPath];a.confirmedAt=null;persist('已采用模型建议');renderDetail();renderQueue();}));document.getElementById('notes').addEventListener('input',e=>{annotation(item).notes=e.target.value;persist();});document.getElementById('previousButton').addEventListener('click',()=>move(-1));document.getElementById('nextButton').addEventListener('click',()=>move(1));document.getElementById('clearButton').addEventListener('click',()=>{state.annotations[item.id]=blankAnnotation();persist('已清除');renderDetail();renderQueue();});document.getElementById('confirmButton').addEventListener('click',()=>{const a=annotation(item);if(!leafSet.has(a.categoryPath.join('\u0000')))return;a.confirmedAt=new Date().toISOString();persist('本条已确认');renderQueue();moveToNextPending();});}
function move(delta){state.index=Math.max(0,Math.min(DATA.items.length-1,state.index+delta));renderQueue();renderDetail();document.querySelector('.main').scrollTop=0;}
function moveToNextPending(){for(let i=state.index+1;i<DATA.items.length;i++){if(!isDone(DATA.items[i])){state.index=i;renderQueue();renderDetail();document.querySelector('.main').scrollTop=0;return;}}for(let i=0;i<state.index;i++){if(!isDone(DATA.items[i])){state.index=i;renderQueue();renderDetail();document.querySelector('.main').scrollTop=0;return;}}renderDetail();}
function exportAnnotations(){const entries=DATA.items.map(item=>{const a=annotation(item);return{id:item.id,title:item.title,url:item.url,humanCategoryPath:a.categoryPath,notes:a.notes||'',confirmedAt:a.confirmedAt,modelPredictions:item.predictions.map(p=>({model:p.label,categoryPath:p.categoryPath,confidence:p.confidence,error:p.error||''}))};});const payload={schemaVersion:1,datasetId:DATA.datasetId,seed:DATA.seed,exportedAt:new Date().toISOString(),completedCount:DATA.items.filter(isDone).length,totalCount:DATA.items.length,entries};const blob=new Blob([JSON.stringify(payload,null,2)],{type:'application/json;charset=utf-8'}),url=URL.createObjectURL(blob),a=document.createElement('a');a.href=url;a.download='Via_书签_50条人工分类_'+new Date().toISOString().slice(0,10)+'.json';a.click();URL.revokeObjectURL(url);document.getElementById('statusMessage').textContent='标注文件已导出。';}
function importAnnotations(file){const reader=new FileReader();reader.onload=()=>{try{const payload=JSON.parse(reader.result);if(payload.datasetId!==DATA.datasetId||!Array.isArray(payload.entries))throw new Error('文件与当前基准集不匹配');for(const entry of payload.entries){if(state.annotations[entry.id])state.annotations[entry.id]=sanitizeAnnotation({categoryPath:entry.humanCategoryPath,notes:entry.notes,confirmedAt:entry.confirmedAt});}persist('进度已导入');applyFilter();document.getElementById('statusMessage').textContent='进度导入成功。若含旧目录，其路径已保存在备注并需重选。';}catch(error){document.getElementById('statusMessage').textContent='导入失败：'+error.message;}};reader.readAsText(file,'utf-8');}
function escapeHTML(value){return String(value??'').replace(/[&<>"']/g,ch=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[ch]));}
function escapeAttr(value){return escapeHTML(value);}
function installDeferControl(){const root=document.getElementById('detail');if(!root)return;const add=()=>{const validation=document.getElementById('validation');if(!validation||document.getElementById('deferButton'))return;const button=document.createElement('button');button.type='button';button.id='deferButton';button.className='btn defer-button';button.textContent='没有合适分类，暂存待人工整理';button.title='当前目录没有合适的下级分类时，保留为待人工整理并允许填写备注';button.addEventListener('click',()=>{const item=DATA.items[state.index];if(!item)return;const a=annotation(item);a.categoryPath=['📥 收件箱','待人工整理'];a.confirmedAt=null;if(!String(a.notes||'').trim())a.notes='当前目录没有合适分类，暂存待人工整理';persist('已暂存待人工整理');renderDetail();renderQueue();});validation.parentElement.insertBefore(button,validation.nextSibling);};add();new MutationObserver(add).observe(root,{childList:true,subtree:true});}
document.getElementById('searchInput').addEventListener('input',e=>{state.query=e.target.value;applyFilter();});document.getElementById('segments').addEventListener('click',e=>{const button=e.target.closest('[data-filter]');if(!button)return;state.filter=button.dataset.filter;document.querySelectorAll('.segment').forEach(el=>el.classList.toggle('active',el===button));applyFilter();});document.getElementById('exportButton').addEventListener('click',exportAnnotations);document.getElementById('importButton').addEventListener('click',()=>document.getElementById('importFile').click());document.getElementById('importFile').addEventListener('change',e=>{if(e.target.files[0])importAnnotations(e.target.files[0]);e.target.value='';});
load();applyFilter();updateProgress();installDeferControl();
</script>
</body>
</html>`
