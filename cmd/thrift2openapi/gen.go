package main

// gen.go 是 thrift2openapi 的核心：thriftgo AST（真 parser，吃得下多行字段/
// 默认值/嵌套注解/include）→ OpenAPI 3.0 文档（#124）。
//
// 消费面锚点（替换各服务手搓的 gen_swagger.py 一类 regex 解析器）：
//   - api.<verb> 注解 → 路由（get/post/put/delete/patch 全支持，不止 get/post）；
//   - 字段绑定注解 api.query/path/header/cookie/body/json/form/none → OpenAPI
//     参数/请求体；未标注字段按 verb 兜底（GET→query，其余→JSON body）；
//   - struct 字段注解与 `//` 注释（ReservedComments）→ 参数/接口 description；
//   - 跨 IDL include 引用（module.Type）→ components/schemas 下的 $ref
//     （消手搓脚本的 $ref 死代码/覆写 bug）；
//   - 路由豁免：-exempt 配置 + api.skip 注解（消 MANUAL_ROUTES 硬编码双写）；
//   - 统一响应包络 -envelope：{code, msg, data: <原响应 schema>}；
//   - 鉴权标记：-auth 全局 security + api.noauth 注解/ -auth-exempt 配置
//     （免 JWT 标记）。

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cloudwego/thriftgo/parser"
	ekiterr "github.com/oekit/pkg/errors"
)

// paramKinds 表驱动 api.* 参数注解 → OpenAPI 参数位置（#186）。
// required=true 表示无视字段 Requiredness 一律必填（path 参数在 OpenAPI
// 中恒必填）；表序即判定优先级（一个字段命中首个存在的注解）。
var paramKinds = []struct {
	anno     string
	in       string
	required bool
}{
	{anno: "api.query", in: "query"},
	{anno: "api.path", in: "path", required: true},
	{anno: "api.header", in: "header"},
	{anno: "api.cookie", in: "cookie"},
}

// Options 是生成配置（main 由 CLI flag 填充，测试直接构造）。
type Options struct {
	// Title/Version/Description 写入 info；Title 缺省取第一个 service 名。
	Title       string
	Version     string
	Description string
	// BasePath 非空时输出 servers: [{url: BasePath}]。
	BasePath string
	// ExemptPaths 是路由豁免表：这些路径不出现在文档（如代码注册的健康检查）。
	ExemptPaths []string
	// AuthScheme 非空（如 "bearerAuth"）时输出 securitySchemes 并给全部路由
	// 挂 security 要求。
	AuthScheme string
	// AuthSchemeDescription 是 securitySchemes 的描述。
	AuthSchemeDescription string
	// AuthExemptPaths 是免鉴权路由（免 JWT 标记）：文档中显式 security: []。
	AuthExemptPaths []string
	// Envelope 开启统一响应包络 {code, msg, data}。
	Envelope bool
	// EnvelopeFields 定制包络字段列表（有序；"data" 处承载业务载荷，其余
	// 按名取类型：code→integer int32、msg/message/trace_id/其它→string）。
	// 空 = 缺省 {code, msg, data}（#281）。
	EnvelopeFields []string
	// ErrorResponses 给每个操作追加的非 200 响应模板（-error-responses，
	// #281）；免鉴权路由跳过 401。
	ErrorResponses []ErrorResponse
	// ExtraRoutes 是 -extra-routes 文件解析出的补录路由（IDL 外路由进
	// 文档，#288）。
	ExtraRoutes []ExtraRoute
}

// httpVerbs 是识别的 api.<verb> 集合（手搓脚本只支持 get/post，这里全支持）。
var httpVerbs = []string{"get", "post", "put", "delete", "patch"}

type generator struct {
	ast     *parser.Thrift
	opts    Options
	doc     *OpenAPIDoc
	schemas *SchemaTable
	// building 防自引用 struct 无限递归（先占位再展开属性）。
	building map[string]bool
}

// Generate 把 thriftgo 解析结果转成 OpenAPI 3.0 文档。
func Generate(ast *parser.Thrift, opts Options) (*OpenAPIDoc, error) {
	g := &generator{
		ast:      ast,
		opts:     opts,
		schemas:  NewSchemaTable(),
		building: map[string]bool{},
	}
	if err := g.run(); err != nil {
		return nil, err
	}
	return g.doc, nil
}

func (g *generator) run() error {
	title := g.opts.Title
	if title == "" {
		if len(g.ast.Services) > 0 {
			title = g.ast.Services[0].Name
		} else {
			title = filepath.Base(g.ast.Filename)
		}
	}
	version := g.opts.Version
	if version == "" {
		version = "1.0.0"
	}
	g.doc = &OpenAPIDoc{
		OpenAPI: "3.0.3",
		Info: &Info{
			Title:       title,
			Description: g.opts.Description,
			Version:     version,
		},
		Paths: NewPathItems(),
	}
	if g.opts.BasePath != "" {
		g.doc.Servers = []*Server{{URL: g.opts.BasePath}}
	}
	seenSvc := map[*parser.Service]bool{}
	seenFn := map[*parser.Function]bool{}
	for _, svc := range g.ast.Services {
		fns, err := g.collectServiceFuncs(svc, seenSvc, seenFn)
		if err != nil {
			return err
		}
		for _, sf := range fns {
			if err := g.genFunction(sf.svc, sf.fn); err != nil {
				return ekiterr.Wrapf(err, "%s.%s", sf.svc.Name, sf.fn.Name)
			}
		}
	}
	// 路由豁免：文档中删除（#124：消 MANUAL_ROUTES 与注册知识双写）。
	for _, p := range g.opts.ExemptPaths {
		g.doc.Paths.Delete(p)
	}
	// 补录路由（#288）：IDL 外手写路由进文档；在豁免删除之后应用——
	// 补录是显式意图，允许覆盖同名 method+path 的内联生成操作。
	if err := g.applyExtraRoutes(); err != nil {
		return err
	}
	if g.schemas.Len() > 0 || g.opts.AuthScheme != "" {
		g.doc.Components = &Components{Schemas: g.schemas}
	}
	if g.opts.AuthScheme != "" {
		ss := NewSecuritySchemeTable()
		desc := g.opts.AuthSchemeDescription
		if desc == "" {
			desc = "全局鉴权（免 JWT 路由见 api.noauth 注解 / -auth-exempt 配置）"
		}
		ss.Set(g.opts.AuthScheme, &SecurityScheme{
			Type:         "http",
			Scheme:       "bearer",
			BearerFormat: "JWT",
			Description:  desc,
		})
		g.doc.Components.SecuritySchemes = ss
	}
	return nil
}

// serviceFunc 是「声明该方法的 service + 方法」对（继承方法归声明它的
// 基服务，OperationID/Tags 不随派生服务声明序漂移）。
type serviceFunc struct {
	svc *parser.Service
	fn  *parser.Function
}

// collectServiceFuncs 收集 svc 及其 extends 链上全部方法（#512）：thrift
// 语义上派生服务拥有基服务的全部方法，基服务可在本文件或 include 中
// （跨 include 时 g.ast.Services 不含基服务，此前其路由静默丢失）。
// seenSvc 防 extends 环；seenFn 按函数指针去重，避免同文件基服务/多派生
// 服务共享基服务时同名路由重复生成。
func (g *generator) collectServiceFuncs(svc *parser.Service, seenSvc map[*parser.Service]bool, seenFn map[*parser.Function]bool) ([]serviceFunc, error) {
	var out []serviceFunc
	for cur := svc; cur != nil; {
		if seenSvc[cur] {
			break
		}
		seenSvc[cur] = true
		for _, fn := range cur.Functions {
			if seenFn[fn] {
				continue
			}
			seenFn[fn] = true
			out = append(out, serviceFunc{svc: cur, fn: fn})
		}
		if cur.Extends == "" {
			break
		}
		base, err := g.resolveService(cur.Extends)
		if err != nil {
			return nil, err
		}
		cur = base
	}
	return out, nil
}

// resolveService 解析 extends 引用的基服务（本文件或 include）。
func (g *generator) resolveService(ref string) (*parser.Service, error) {
	cu, name := g.splitRef(ref)
	for _, s := range cu.Services {
		if s.Name == name {
			return s, nil
		}
	}
	return nil, ekiterr.Newf("找不到 extends 的基服务 %q", ref)
}

// genFunction 处理单个 service 方法：识别 api.<verb> 路由并生成 operation。
// 无 api.<verb> 注解的方法（纯 RPC）不进 HTTP 文档。
func (g *generator) genFunction(svc *parser.Service, fn *parser.Function) error {
	// api.skip：IDL 内声明路由但明确不进文档（豁免注解，消配置双写）。
	if annoBool(fn.Annotations, "api.skip") {
		return nil
	}
	for _, verb := range httpVerbs {
		route, ok := annoValue(fn.Annotations, "api."+verb)
		if !ok {
			continue
		}
		op, err := g.genOperation(svc, fn, verb, route)
		if err != nil {
			return err
		}
		pi := g.doc.Paths.Get(openAPIPath(route))
		switch verb {
		case "get":
			pi.Get = op
		case "post":
			pi.Post = op
		case "put":
			pi.Put = op
		case "delete":
			pi.Delete = op
		case "patch":
			pi.Patch = op
		}
	}
	return nil
}

func (g *generator) genOperation(svc *parser.Service, fn *parser.Function, verb, route string) (*Operation, error) {
	op := &Operation{
		Summary:     fn.Name,
		Description: cleanComment(fn.ReservedComments),
		Tags:        []string{svc.Name},
		OperationID: svc.Name + "." + fn.Name,
		Responses:   NewResponses(),
	}

	var params []*Param
	var jsonProps, formProps *Properties
	var jsonReq, formReq []string
	var wholeBody *Schema

	for _, arg := range fn.Arguments {
		if v, ok := annoValue(arg.Annotations, "api.body"); ok && v == "*" {
			// api.body="*"：整个参数体作为请求体。
			s, err := g.schemaForType(arg.Type)
			if err != nil {
				return nil, err
			}
			wholeBody = s
			continue
		}
		if arg.Type.Category != parser.Category_Struct {
			// 非 struct 参数（兜底简化）：按 query 参数输出。
			s, err := g.schemaForType(arg.Type)
			if err != nil {
				return nil, err
			}
			g.applyDefault(s, arg.Type, arg.Default)
			params = append(params, &Param{
				Name:        arg.Name,
				In:          "query",
				Description: cleanComment(arg.ReservedComments),
				Required:    arg.Requiredness == parser.FieldType_Required,
				Schema:      s,
			})
			continue
		}
		st, err := g.resolveStruct(arg.Type)
		if err != nil {
			return nil, err
		}
		for _, f := range st.Fields {
			if annoBool(f.Annotations, "api.none") {
				continue
			}
			name := f.Name
			desc := cleanComment(f.ReservedComments)
			s, err := g.schemaForType(f.Type)
			if err != nil {
				return nil, ekiterr.Wrapf(err, "field %s", f.Name)
			}
			g.applyDefault(s, f.Type, f.Default)
			// api.query/path/header/cookie 四个 case 逐行同构（#186）：表驱动收敛，
			// 单一循环内一次扫描同时判存在与取名；新增参数位置（如 api.grpc）
			// 只加一行 paramKinds 表项。
			matched := false
			for _, pk := range paramKinds {
				v, ok := annoLookup(f.Annotations, pk.anno)
				if !ok {
					continue
				}
				if v != "" {
					name = v
				}
				params = append(params, &Param{Name: name, In: pk.in, Description: desc,
					Required: pk.required || f.Requiredness == parser.FieldType_Required, Schema: s})
				matched = true
				break
			}
			if matched {
				continue
			}
			switch {
			case hasAnno(f.Annotations, "api.form"), hasAnno(f.Annotations, "api.file"):
				if formProps == nil {
					formProps = NewProperties()
				}
				if v, ok := annoValue(f.Annotations, "api.form"); ok && v != "" {
					name = v
				}
				g.decorateSchema(s, desc, f.Type, f.Default)
				formProps.Set(name, s)
				if f.Requiredness == parser.FieldType_Required {
					formReq = appendRequired(formReq, name)
				}
			default:
				// api.body / api.json / 未标注：GET 兜底 query，其余进 JSON body。
				if v, ok := annoValue(f.Annotations, "api.body"); ok && v != "" {
					name = v
				}
				if v, ok := annoValue(f.Annotations, "api.json"); ok && v != "" {
					name = v
				}
				if verb == "get" {
					params = append(params, &Param{Name: name, In: "query", Description: desc,
						Required: f.Requiredness == parser.FieldType_Required, Schema: s})
					continue
				}
				if jsonProps == nil {
					jsonProps = NewProperties()
				}
				g.decorateSchema(s, desc, f.Type, f.Default)
				jsonProps.Set(name, s)
				if f.Requiredness == parser.FieldType_Required {
					jsonReq = appendRequired(jsonReq, name)
				}
			}
		}
	}

	// 请求体。
	switch {
	case wholeBody != nil:
		mt := NewMediaTypes()
		mt.Set("application/json", &MediaType{Schema: wholeBody})
		op.RequestBody = &RequestBody{Required: true, Content: mt}
	default:
		content := NewMediaTypes()
		if jsonProps != nil && jsonProps.Len() > 0 {
			content.Set("application/json", &MediaType{Schema: &Schema{
				Type: "object", Properties: jsonProps, Required: jsonReq,
			}})
		}
		if formProps != nil && formProps.Len() > 0 {
			content.Set("multipart/form-data", &MediaType{Schema: &Schema{
				Type: "object", Properties: formProps, Required: formReq,
			}})
		}
		if len(content.keys) > 0 {
			op.RequestBody = &RequestBody{Required: true, Content: content}
		}
	}

	// path 参数校验（双向）：静默生成错误文档比失败更糟（手搓脚本的破损面
	// 之一）。正向——已声明的 path 参数必须出现在模板中；反向——模板里的每个
	// {name} 必须有对应 path 参数（OpenAPI 3.0 要求路径模板表达式必须声明，
	// #511：此前反方向静默过检）。
	tpl := openAPIPath(route)
	pathParams := make(map[string]bool, len(params))
	for _, p := range params {
		if p.In != "path" {
			continue
		}
		if !strings.Contains(tpl, "{"+p.Name+"}") {
			return nil, ekiterr.Newf("path 参数 %q 未出现在路由模板 %q 中", p.Name, tpl)
		}
		pathParams[p.Name] = true
	}
	for _, name := range pathTemplateVars(tpl) {
		if !pathParams[name] {
			return nil, ekiterr.Newf("路由模板 %q 中的路径变量 %q 未声明对应的 path 参数", tpl, name)
		}
	}
	op.Parameters = params

	// 响应：返回类型 → 200 schema（可选统一包络）。
	if fn.FunctionType != nil && !fn.Void {
		s, err := g.schemaForType(fn.FunctionType)
		if err != nil {
			return nil, err
		}
		if g.opts.Envelope {
			s = buildEnvelope(s, g.opts.EnvelopeFields)
		}
		resp := &Response{Description: respDesc(fn)}
		mt := NewMediaTypes()
		mt.Set("application/json", &MediaType{Schema: s})
		resp.Content = mt
		op.Responses.Set("200", resp)
	} else {
		op.Responses.Set("200", &Response{Description: respDesc(fn)})
	}

	// 免鉴权判定（api.noauth / -auth-exempt）：security 与错误响应模板共用。
	noAuth := annoBool(fn.Annotations, "api.noauth") || containsPath(g.opts.AuthExemptPaths, tpl)

	// 统一错误响应模板（-error-responses，#281）：免鉴权路由跳过 401。
	g.applyErrorResponses(op, noAuth)

	// 鉴权标记：全局 security（-auth）；免 JWT 显式置空，文档读者可分辨
	// 「无要求」与「未标记」。
	if g.opts.AuthScheme != "" {
		if noAuth {
			op.Security = &SecurityReqs{}
		} else {
			op.Security = &SecurityReqs{Schemes: []string{g.opts.AuthScheme}}
		}
	}
	return op, nil
}

// buildEnvelope 依据字段列表构造统一响应包络（#281）。
//
// fields 空 = 缺省 {code, msg, data}；"data" 处承载业务载荷，其余按字段名
// 取类型：code→integer int32（必填）、msg/message→string（必填）、
// trace_id/其它→string（可选，调用方可自行在 extra-routes 里给 schema）。
// 字段顺序即输出顺序——消费方（octopus #281）的 {code, data, message,
// trace_id} 形态逐字段可配。
func buildEnvelope(data *Schema, fields []string) *Schema {
	// 缺省形态的 description 逐字保留（golden 钉住的历史文案）。
	if len(fields) == 0 {
		fields = []string{"code", "msg", "data"}
	}
	p := NewProperties()
	var required []string
	for _, name := range fields {
		switch name {
		case "data":
			p.Set("data", data)
		case "code":
			p.Set("code", &Schema{Type: "integer", Format: "int32", Description: "业务码，0=成功"})
			required = append(required, name)
		case "msg", "message":
			p.Set(name, &Schema{Type: "string", Description: "错误信息，成功时为空"})
			required = append(required, name)
		case "trace_id":
			p.Set(name, &Schema{Type: "string", Description: "链路追踪 ID"})
		default:
			p.Set(name, &Schema{Type: "string"})
		}
	}
	desc := "统一响应包络（-envelope：" + strings.Join(fields, ",") + "）"
	if fields[0] == "code" && len(fields) == 3 && fields[1] == "msg" && fields[2] == "data" {
		desc = "统一响应包络（-envelope）：code=0 成功，msg=错误信息，data=业务载荷"
	}
	return &Schema{
		Type:        "object",
		Description: desc,
		Properties:  p,
		Required:    required,
	}
}

// schemaForType 把 thrift Type 转 OpenAPI Schema（struct/enum 进 components，
// 其余内联）。
func (g *generator) schemaForType(t *parser.Type) (*Schema, error) {
	if t == nil {
		return nil, ekiterr.New("nil type")
	}
	// typedef 解引用（含跨文件 typedef）。
	if td, ok := g.resolveTypedef(t); ok {
		return g.schemaForType(td.Type)
	}
	switch t.Category {
	case parser.Category_Bool:
		return &Schema{Type: "boolean"}, nil
	case parser.Category_Byte:
		return &Schema{Type: "integer", Format: "int32"}, nil
	case parser.Category_I16:
		return &Schema{Type: "integer", Format: "int32"}, nil
	case parser.Category_I32:
		return &Schema{Type: "integer", Format: "int32"}, nil
	case parser.Category_I64:
		return &Schema{Type: "integer", Format: "int64"}, nil
	case parser.Category_Double:
		return &Schema{Type: "number", Format: "double"}, nil
	case parser.Category_String:
		return &Schema{Type: "string"}, nil
	case parser.Category_Binary:
		return &Schema{Type: "string", Format: "byte"}, nil
	case parser.Category_List, parser.Category_Set:
		items, err := g.schemaForType(t.ValueType)
		if err != nil {
			return nil, err
		}
		s := &Schema{Type: "array", Items: items}
		if t.Category == parser.Category_Set {
			s.UniqueItems = true
		}
		return s, nil
	case parser.Category_Map:
		vs, err := g.schemaForType(t.ValueType)
		if err != nil {
			return nil, err
		}
		s := &Schema{Type: "object", AdditionalProperties: vs}
		if t.KeyType != nil && t.KeyType.Category != parser.Category_String {
			s.Description = "thrift map 的 key 类型为 " + t.KeyType.Name +
				"（OpenAPI 3.0 仅表达 string key，按值类型输出）"
		}
		return s, nil
	case parser.Category_Enum:
		e, err := g.resolveEnum(t)
		if err != nil {
			return nil, err
		}
		return g.enumSchema(t.Name, e), nil
	case parser.Category_Struct:
		st, err := g.resolveStruct(t)
		if err != nil {
			return nil, err
		}
		return g.structSchema(t.Name, st), nil
	default:
		return nil, ekiterr.Newf("不支持的 thrift 类型 %q (category=%d)", t.Name, t.Category)
	}
}

// structSchema 注册 struct schema 并返回 $ref。自引用安全：先登记占位再展开。
func (g *generator) structSchema(name string, st *parser.StructLike) *Schema {
	if existing := g.schemas.Get(name); existing != nil {
		return refSchema(name)
	}
	if g.building[name] {
		return refSchema(name)
	}
	g.building[name] = true
	props := NewProperties()
	var required []string
	for _, f := range st.Fields {
		s, err := g.schemaForType(f.Type)
		if err == nil {
			g.decorateSchema(s, cleanComment(f.ReservedComments), f.Type, f.Default)
			props.Set(f.Name, s)
			if f.Requiredness == parser.FieldType_Required {
				required = appendRequired(required, f.Name)
			}
		}
	}
	schema := &Schema{
		Type:        "object",
		Description: cleanComment(st.ReservedComments),
		Properties:  props,
		Required:    required,
	}
	g.schemas.Set(name, schema)
	return refSchema(name)
}

// enumSchema 注册 enum schema（thrift enum 在线上按 i32 传输）。
func (g *generator) enumSchema(name string, e *parser.Enum) *Schema {
	if existing := g.schemas.Get(name); existing != nil {
		return refSchema(name)
	}
	vals := make([]any, 0, len(e.Values))
	var pairs []string
	for _, v := range e.Values {
		vals = append(vals, v.Value)
		pairs = append(pairs, fmt.Sprintf("%s=%d", v.Name, v.Value))
	}
	g.schemas.Set(name, &Schema{
		Type:        "integer",
		Format:      "int32",
		Description: strings.TrimSpace(cleanComment(e.ReservedComments) + "\n取值：" + strings.Join(pairs, ", ")),
		Enum:        vals,
	})
	return refSchema(name)
}

// resolveStruct 解析 struct 引用（本文件或 include）。
func (g *generator) resolveStruct(t *parser.Type) (*parser.StructLike, error) {
	cu, name := g.splitRef(t.Name)
	if st, ok := cu.GetStruct(name); ok {
		return st, nil
	}
	if st, ok := cu.GetUnion(name); ok {
		return st, nil
	}
	return nil, ekiterr.Newf("找不到 struct %q", t.Name)
}

// resolveEnum 解析 enum 引用（本文件或 include）。
func (g *generator) resolveEnum(t *parser.Type) (*parser.Enum, error) {
	cu, name := g.splitRef(t.Name)
	if e, ok := cu.GetEnum(name); ok {
		return e, nil
	}
	return nil, ekiterr.Newf("找不到 enum %q", t.Name)
}

// resolveTypedef 解析 typedef 引用（本文件或 include）。
func (g *generator) resolveTypedef(t *parser.Type) (*parser.Typedef, bool) {
	cu, name := g.splitRef(t.Name)
	if td, ok := cu.GetTypedef(name); ok {
		return td, true
	}
	return nil, false
}

// splitRef 把 "module.Type" 拆成（对应 include 的 AST, 本地名）；无前缀则
// 返回主 IDL。
func (g *generator) splitRef(name string) (*parser.Thrift, string) {
	if i := strings.LastIndex(name, "."); i > 0 {
		mod, local := name[:i], name[i+1:]
		for _, inc := range g.ast.Includes {
			base := strings.TrimSuffix(filepath.Base(inc.Path), ".thrift")
			if base == mod && inc.Reference != nil {
				return inc.Reference, local
			}
		}
	}
	return g.ast, name
}

// annoLookup 单次扫描返回注解存在性与首个值；bare 注解（无值）返回 ("", true)。
func annoLookup(annos parser.Annotations, key string) (string, bool) {
	for _, a := range annos {
		if a.Key == key {
			if len(a.Values) > 0 {
				return a.Values[0], true
			}
			return "", true
		}
	}
	return "", false
}

// annoValue 取注解首个值。
func annoValue(annos parser.Annotations, key string) (string, bool) {
	for _, a := range annos {
		if a.Key == key && len(a.Values) > 0 {
			return a.Values[0], true
		}
	}
	return "", false
}

// annoBool 布尔注解判定（#223）：注解存在即为真，唯一例外是显式写出的
// 非真值（如 api.skip = "false"）判假——与 annoLookup 的 bare 语义对齐。
//
// 此前 api.skip/api.none/api.noauth 走 annoValue + truthy：annoValue 要求
// len(Values) > 0，bare 形态（注解在、值列表空）直接 ok=false 被静默吞掉，
// 与同文件 annoLookup「bare 返回 ("", true)」的语义分裂——写
// `(api.skip)` / `(api.none)` 的 IDL 生成的文档里注解毫无效果，且无任何
// 报错。thriftgo 文法 `Annotation <- Identifier EQUAL Literal` 要求带值，
// 但 AST 既可由 ParseFile 之外的路径构造，值列表也可能是空切片（见
// annoLookup 的 bare 分支），布尔位必须按「存在即真」兜底。
//
// 语义表：
//   - 注解不存在            → false
//   - 注解存在、值为空/bare  → true   （bare 形态，#223 修复点）
//   - 值 truthy("true"/"1"/"yes") → true
//   - 其余显式值（"false"/"0"/"no"/任意）→ false
func annoBool(annos parser.Annotations, key string) bool {
	v, ok := annoLookup(annos, key)
	if !ok {
		return false
	}
	if v == "" {
		// bare（无值）或显式空串：存在即真，与 annoLookup 的 bare 口径一致。
		return true
	}
	return truthy(v)
}

// hasAnno 判断注解是否存在（值可为空）。
func hasAnno(annos parser.Annotations, key string) bool {
	_, ok := annoLookup(annos, key)
	return ok
}

// truthy 宽松布尔："true"/"1"/"yes"。
func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1", "yes":
		return true
	}
	return false
}

// openAPIPath 把 hertz 风格 ":param" 转成 OpenAPI "{param}"。
func openAPIPath(route string) string {
	segs := strings.Split(route, "/")
	for i, s := range segs {
		if strings.HasPrefix(s, ":") {
			segs[i] = "{" + s[1:] + "}"
		}
	}
	return strings.Join(segs, "/")
}

// cleanComment 把 thrift `//` 注释块转成 description。
func cleanComment(s string) string {
	if s == "" {
		return ""
	}
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		l = strings.TrimSpace(l)
		l = strings.TrimPrefix(l, "//")
		l = strings.TrimSpace(l)
		out = append(out, l)
	}
	// 去掉尾部空行。
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

// containsPath 判断路径是否在列表中（支持忽略尾斜杠差异）。
func containsPath(list []string, path string) bool {
	norm := func(p string) string { return strings.TrimSuffix(p, "/") }
	for _, p := range list {
		if norm(p) == norm(path) {
			return true
		}
	}
	return false
}

// respDesc 生成响应描述。
func respDesc(fn *parser.Function) string {
	if c := cleanComment(fn.ReservedComments); c != "" {
		return strings.SplitN(c, "\n", 2)[0]
	}
	return "成功响应"
}

// appendRequired 追加 required 字段名（首次出现保序、重复跳过）：多参数
// 摊平可能带同名 required 字段，OpenAPI 3.0 要求 required 数组元素唯一
// （#513：此前 [name name] 违反规范）。
func appendRequired(list []string, name string) []string {
	if slices.Contains(list, name) {
		return list
	}
	return append(list, name)
}

// pathTemplateVars 提取 OpenAPI 路径模板中的 {name} 变量（保序去重）。
func pathTemplateVars(tpl string) []string {
	var vars []string
	seen := map[string]bool{}
	for {
		i := strings.IndexByte(tpl, '{')
		if i < 0 {
			break
		}
		tpl = tpl[i+1:]
		j := strings.IndexByte(tpl, '}')
		if j < 0 {
			break
		}
		name := tpl[:j]
		if name != "" && !seen[name] {
			seen[name] = true
			vars = append(vars, name)
		}
		tpl = tpl[j+1:]
	}
	return vars
}

// decorateSchema 给请求体属性 schema 补 description 与 default（参数的
// description 在 Param 层，不重复）。$ref schema 不加描述（OpenAPI 3.0 中
// $ref 与 siblings 互斥）；但枚举字段的默认值必须保住（#510）：用
// allOf:[$ref] 包裹后再挂 default，既符合规范又不丢默认值。
func (g *generator) decorateSchema(s *Schema, desc string, t *parser.Type, def *parser.ConstValue) {
	if s == nil {
		return
	}
	if s.Ref != "" {
		if bt := g.baseType(t); bt != nil && bt.Category == parser.Category_Enum {
			if v := g.defaultFor(t, def); v != nil {
				ref := s.Ref
				*s = Schema{AllOf: []*Schema{{Ref: ref}}, Default: v}
			}
		}
		return
	}
	if s.Description == "" && desc != "" {
		s.Description = desc
	}
	g.applyDefault(s, t, def)
}

// applyDefault 只补 default（参数路径用：description 已在 Param 层）。
func (g *generator) applyDefault(s *Schema, t *parser.Type, def *parser.ConstValue) {
	if s == nil || s.Ref != "" {
		return
	}
	if v := g.defaultFor(t, def); v != nil {
		s.Default = v
	}
}

// defaultFor 按目标类型把 thrift 默认值收敛成符合 schema 类型的 JSON 值
// （#510）：thriftgo 把 bool 字面量（true/false）与 enum 值引用
// （Status.ACTIVE）都解析为 ConstIdentifier，原样 unquote 会输出字符串
// "true"/"Status.ACTIVE"——按目标类型收敛为 bool / enum 数值。
func (g *generator) defaultFor(t *parser.Type, def *parser.ConstValue) any {
	if def == nil || def.TypedValue == nil {
		return nil
	}
	bt := g.baseType(t)
	if def.Type == parser.ConstType_ConstIdentifier && def.TypedValue.Identifier != nil {
		ident := unquote(*def.TypedValue.Identifier)
		if bt != nil {
			switch bt.Category {
			case parser.Category_Bool:
				switch ident {
				case "true":
					return true
				case "false":
					return false
				}
			case parser.Category_Enum:
				if e, err := g.resolveEnum(bt); err == nil {
					if v, ok := enumValueByName(e, ident); ok {
						return v
					}
				}
			}
		}
		return ident
	}
	if def.Type == parser.ConstType_ConstList && bt != nil &&
		(bt.Category == parser.Category_List || bt.Category == parser.Category_Set) {
		out := make([]any, 0, len(def.TypedValue.List))
		for _, item := range def.TypedValue.List {
			if v := g.defaultFor(bt.ValueType, item); v != nil {
				out = append(out, v)
			}
		}
		return out
	}
	return constToAny(def)
}

// baseType 解引用 typedef 链（含跨文件 typedef），带深度上限防畸形环。
func (g *generator) baseType(t *parser.Type) *parser.Type {
	for i := 0; t != nil && i < 64; i++ {
		td, ok := g.resolveTypedef(t)
		if !ok {
			return t
		}
		t = td.Type
	}
	return t
}

// enumValueByName 按枚举值名查数值；ident 可为 "Status.ACTIVE" /
// "module.Status.ACTIVE" / "ACTIVE"，取最后一段匹配。
func enumValueByName(e *parser.Enum, ident string) (int64, bool) {
	if e == nil {
		return 0, false
	}
	name := ident
	if i := strings.LastIndex(name, "."); i >= 0 {
		name = name[i+1:]
	}
	for _, v := range e.Values {
		if v.Name == name {
			return v.Value, true
		}
	}
	return 0, false
}

// constToAny 把 thrift ConstValue 转 OpenAPI default（标量与列表；map 默认值
// 罕见，跳过）。类型相关收敛见 defaultFor。
func constToAny(cv *parser.ConstValue) any {
	if cv == nil || cv.TypedValue == nil {
		return nil
	}
	tv := cv.TypedValue
	switch cv.Type {
	case parser.ConstType_ConstInt:
		if tv.Int != nil {
			return *tv.Int
		}
	case parser.ConstType_ConstDouble:
		if tv.Double != nil {
			return *tv.Double
		}
	case parser.ConstType_ConstLiteral:
		if tv.Literal != nil {
			return unquote(*tv.Literal)
		}
	case parser.ConstType_ConstIdentifier:
		if tv.Identifier != nil {
			return unquote(*tv.Identifier)
		}
	case parser.ConstType_ConstList:
		out := make([]any, 0, len(tv.List))
		for _, item := range tv.List {
			if v := constToAny(item); v != nil {
				out = append(out, v)
			}
		}
		return out
	}
	return nil
}

// unquote 去掉字面量的引号并解码常见转义序列（thriftgo 保留原文：源码
// "line1\nline2" 的 Literal 仍是字面反斜杠形态；OpenAPI default 应为实际
// 字符，否则按文档取值拿到的是转义原文，#510）。
func unquote(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			s = s[1 : len(s)-1]
		}
	}
	return unescapeLiteral(s)
}

// unescapeLiteral 解码 thrift 字符串字面量里的转义序列（\n \t \r \\ \" \' \0）。
func unescapeLiteral(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '0':
			b.WriteByte(0)
		case '\\', '"', '\'':
			b.WriteByte(s[i])
		default:
			b.WriteByte('\\')
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
