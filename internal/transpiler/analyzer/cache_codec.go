package analyzer

// Hand-rolled binary codec for CachedRichAST.
//
// Why this exists: gob.Decode is the dominant per-cache-hit cost on CI
// runners. Profiling on the apex transpile of cmd/main.gala in gala_team
// (~26 cached packages, the largest at 417 KB) showed gob spending most of
// its time in reflection — 43k allocations per decode of the largest entry.
// Replacing it with a tagged-union binary format keeps the on-disk shape
// straight (no schema generator, no third-party deps) and drops decode to
// a fraction of the gob baseline by skipping reflection entirely.
//
// Format: a fixed magic+version header, then each field of CachedRichAST
// is emitted in declaration order. Strings are length-prefixed. Maps and
// slices are length-prefixed. Pointer fields are nil-prefixed (1 byte:
// 0=nil, 1=present). The Type interface is encoded with a 1-byte tag
// identifying the concrete variant; nil interface values use tag 0.
//
// Backward compatibility: the cache directory key embeds CacheVersion,
// which is bumped alongside every layout change (v2 introduced this
// codec; v3 added doc comments). Older caches live under their own
// version-keyed directory and are pruned by the existing stale-cache GC.
// The magic's trailing byte is the second line of defence, for a blob
// that reaches a newer reader some other way.
import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"

	"martianoff/gala/internal/transpiler"
)

// codecMagic identifies a binary cache blob. The trailing byte is the
// format version; bump alongside CacheVersion when the layout changes.
var codecMagic = [4]byte{'G', 'A', 'C', 0x10}

const (
	typeTagNil        uint8 = 0 // nil interface
	typeTagBasic      uint8 = 1
	typeTagNamed      uint8 = 2
	typeTagGeneric    uint8 = 3
	typeTagArray      uint8 = 4
	typeTagMap        uint8 = 5
	typeTagPointer    uint8 = 6
	typeTagFunc       uint8 = 7
	typeTagNilType    uint8 = 8 // concrete NilType{}
	typeTagVoid       uint8 = 9
	typeTagPtr        uint8 = 10 // non-null pointer Ptr[T]
	typeTagChan       uint8 = 11
	typeTagStruct     uint8 = 12
	typeTagFixedArray uint8 = 13 // a Go array, `[Len]Elem`
	typeTagInterface  uint8 = 14
)

// encodeCachedRichAST serializes c using the binary codec. The returned
// byte slice can be persisted directly; decodeCachedRichAST is its
// inverse.
func encodeCachedRichAST(c *CachedRichAST) ([]byte, error) {
	if c == nil {
		return nil, errors.New("cache codec: nil CachedRichAST")
	}
	// Pre-allocate; ~realistic packages weigh in around the size of the
	// gob output, so 256 KiB is a reasonable starting capacity.
	e := &encoder{buf: make([]byte, 0, 256*1024)}
	e.buf = append(e.buf, codecMagic[:]...)
	e.writeString(c.PackageName)
	e.writeString(c.PackageDoc)
	e.writeStringTypeMetaMap(c.Types)
	e.writeStringFuncMetaMap(c.Functions)
	e.writeStringStringMap(c.Packages)
	e.writeStringCompanionMap(c.CompanionObjects)
	e.writeGoExports(c.GoExports)
	e.writeGoTypeInfoPtr(c.GoTypeInfo)
	e.writeStringTypeMap(c.TypeAliases)
	e.writeStringStringMap(c.ImportPathMap)
	e.writeStringPackageValMap(c.PackageVals)
	e.writeStringStringMap(c.EmbedExports)
	e.writeString(c.DepsHash)
	e.writeStringSlice(c.DirectImports)
	if e.err != nil {
		return nil, e.err
	}
	return e.buf, nil
}

// decodeCachedRichAST is the inverse of encodeCachedRichAST. It returns
// an error if the input does not begin with the expected magic+version
// header or if any length prefix is inconsistent with the buffer size.
func decodeCachedRichAST(data []byte) (*CachedRichAST, error) {
	if len(data) < len(codecMagic) {
		return nil, fmt.Errorf("cache codec: input too short (%d bytes)", len(data))
	}
	if data[0] != codecMagic[0] || data[1] != codecMagic[1] || data[2] != codecMagic[2] {
		return nil, errors.New("cache codec: bad magic")
	}
	if data[3] != codecMagic[3] {
		return nil, fmt.Errorf("cache codec: unsupported version %d", data[3])
	}
	d := &decoder{buf: data[len(codecMagic):]}
	out := &CachedRichAST{}
	out.PackageName = d.readString()
	out.PackageDoc = d.readString()
	out.Types = d.readStringTypeMetaMap()
	out.Functions = d.readStringFuncMetaMap()
	out.Packages = d.readStringStringMap()
	out.CompanionObjects = d.readStringCompanionMap()
	out.GoExports = d.readGoExports()
	out.GoTypeInfo = d.readGoTypeInfoPtr()
	out.TypeAliases = d.readStringTypeMap()
	out.ImportPathMap = d.readStringStringMap()
	out.PackageVals = d.readStringPackageValMap()
	out.EmbedExports = d.readStringStringMap()
	out.DepsHash = d.readString()
	out.DirectImports = d.readStringSlice()
	if d.err != nil {
		return nil, d.err
	}
	return out, nil
}

// -------- encoder --------

type encoder struct {
	buf []byte
	err error
}

func (e *encoder) writeUvarint(v uint64) {
	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(tmp[:], v)
	e.buf = append(e.buf, tmp[:n]...)
}

func (e *encoder) writeByte(b byte) { e.buf = append(e.buf, b) }

func (e *encoder) writeBool(b bool) {
	if b {
		e.buf = append(e.buf, 1)
	} else {
		e.buf = append(e.buf, 0)
	}
}

func (e *encoder) writeInt32(v int32) {
	var tmp [4]byte
	binary.LittleEndian.PutUint32(tmp[:], uint32(v))
	e.buf = append(e.buf, tmp[:]...)
}

func (e *encoder) writeString(s string) {
	e.writeUvarint(uint64(len(s)))
	e.buf = append(e.buf, s...)
}

func (e *encoder) writeStringSlice(s []string) {
	e.writeUvarint(uint64(len(s)))
	for _, v := range s {
		e.writeString(v)
	}
}

// writeStringSet emits the true-valued keys of a set, sorted so the
// encoding is deterministic.
func (e *encoder) writeStringSet(m map[string]bool) {
	keys := make([]string, 0, len(m))
	for k, v := range m {
		if v {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	e.writeStringSlice(keys)
}

func (e *encoder) writeBoolSlice(s []bool) {
	e.writeUvarint(uint64(len(s)))
	for _, v := range s {
		e.writeBool(v)
	}
}

func (e *encoder) writeStringStringMap(m map[string]string) {
	e.writeUvarint(uint64(len(m)))
	for k, v := range m {
		e.writeString(k)
		e.writeString(v)
	}
}

func (e *encoder) writeSourcePos(p transpiler.SourcePos) {
	e.writeInt32(int32(p.Line))
	e.writeInt32(int32(p.Column))
}

func (e *encoder) writeStringSourcePosMap(m map[string]transpiler.SourcePos) {
	e.writeUvarint(uint64(len(m)))
	for k, v := range m {
		e.writeString(k)
		e.writeSourcePos(v)
	}
}

func (e *encoder) writeDefaultExpr(d transpiler.DefaultExpr) {
	e.writeString(d.Text)
	e.writeSourcePos(d.Pos)
	e.writeBool(d.Scope != nil)
	if d.Scope != nil {
		e.writeString(d.Scope.PkgPath)
		e.writeStringStringMap(d.Scope.Imports)
		e.writeStringStringMap(d.Scope.DotImports)
		e.writeStringSlice(d.Scope.PrivateVals)
		e.writeStringSlice(d.Scope.PrivateEmbeds)
	}
}

// writeDefaultExprs emits a parameter-default table: a count, then
// (index, default) pairs.
func (e *encoder) writeDefaultExprs(exprs map[int]transpiler.DefaultExpr) {
	e.writeUvarint(uint64(len(exprs)))
	for idx, def := range exprs {
		e.writeInt32(int32(idx))
		e.writeDefaultExpr(def)
	}
}

// writeFieldDefaults emits a struct's field-default table: a count, then
// (field name, default) pairs.
func (e *encoder) writeFieldDefaults(defaults map[string]transpiler.DefaultExpr) {
	e.writeUvarint(uint64(len(defaults)))
	for name, def := range defaults {
		e.writeString(name)
		e.writeDefaultExpr(def)
	}
}

// writeType emits a tagged Type. Recursive Type values are emitted via
// the same routine so nested generic shapes (e.g. Future[Either[A, B]])
// round-trip transparently.
func (e *encoder) writeType(t transpiler.Type) {
	if t == nil {
		e.writeByte(typeTagNil)
		return
	}
	switch v := t.(type) {
	case transpiler.BasicType:
		e.writeByte(typeTagBasic)
		e.writeString(v.Name)
	case transpiler.NamedType:
		e.writeByte(typeTagNamed)
		e.writeString(v.Package)
		e.writeString(v.Name)
		e.writeString(v.ImportPath)
	case transpiler.GenericType:
		e.writeByte(typeTagGeneric)
		e.writeType(v.Base)
		e.writeUvarint(uint64(len(v.Params)))
		for _, p := range v.Params {
			e.writeType(p)
		}
	case transpiler.ArrayType:
		if v.Fixed {
			e.writeByte(typeTagFixedArray)
			e.writeUvarint(uint64(v.Len))
		} else {
			e.writeByte(typeTagArray)
		}
		e.writeType(v.Elem)
	case transpiler.MapType:
		e.writeByte(typeTagMap)
		e.writeType(v.Key)
		e.writeType(v.Elem)
	case transpiler.ChanType:
		e.writeByte(typeTagChan)
		e.writeUvarint(uint64(v.Dir))
		e.writeType(v.Elem)
	case transpiler.StructType:
		e.writeByte(typeTagStruct)
		e.writeBool(v.Inexact)
		e.writeUvarint(uint64(len(v.Fields)))
		for _, f := range v.Fields {
			e.writeString(f.Name)
			e.writeBool(f.Embedded)
			e.writeString(f.Tag)
			e.writeType(f.Type)
		}
	case transpiler.InterfaceType:
		e.writeByte(typeTagInterface)
		e.writeUvarint(uint64(len(v.Methods)))
		for _, m := range v.Methods {
			e.writeString(m.Name)
			e.writeType(m.Type)
		}
	case transpiler.PointerType:
		if v.NonNull {
			e.writeByte(typeTagPtr)
		} else {
			e.writeByte(typeTagPointer)
		}
		e.writeType(v.Elem)
	case transpiler.FuncType:
		e.writeByte(typeTagFunc)
		e.writeUvarint(uint64(len(v.Params)))
		for _, p := range v.Params {
			e.writeType(p)
		}
		e.writeUvarint(uint64(len(v.Results)))
		for _, p := range v.Results {
			e.writeType(p)
		}
		e.writeBoolSlice(v.Inout)
		e.writeBool(v.Variadic)
	case transpiler.NilType:
		e.writeByte(typeTagNilType)
	case transpiler.VoidType:
		e.writeByte(typeTagVoid)
	default:
		if e.err == nil {
			e.err = fmt.Errorf("cache codec: unknown Type variant %T", t)
		}
	}
}

func (e *encoder) writeTypeSlice(s []transpiler.Type) {
	e.writeUvarint(uint64(len(s)))
	for _, t := range s {
		e.writeType(t)
	}
}

func (e *encoder) writeStringTypeMap(m map[string]transpiler.Type) {
	e.writeUvarint(uint64(len(m)))
	for k, v := range m {
		e.writeString(k)
		e.writeType(v)
	}
}

func (e *encoder) writeMethodMeta(m *transpiler.MethodMetadata) {
	if m == nil {
		e.writeBool(false)
		return
	}
	e.writeBool(true)
	e.writeString(m.Name)
	e.writeString(m.Package)
	e.writeString(m.Doc)
	e.writeSourcePos(m.Pos)
	e.writeTypeSlice(m.ParamTypes)
	e.writeStringSlice(m.ParamNames)
	e.writeType(m.ReturnType)
	e.writeStringSlice(m.TypeParams)
	e.writeStringTypeMap(m.TypeParamConstraints)
	e.writeDefaultExprs(m.DefaultExprs)
	e.writeString(m.ReceiverName)
	e.writeBool(m.IsGeneric)
	e.writeString(m.DefinedIn)
	e.writeBool(m.PointerReceiver)
	e.writeBool(m.PtrReceiver)
	e.writeBool(m.Variadic)
	e.writeBool(m.GoDeclared)
	e.writeBool(m.OfTypeDecl)
	e.writeTypeSlice(m.GoResults)
	e.writeBorrowSummary(m.Borrow)
	e.writeBool(m.InoutReceiver)
	e.writeBoolSlice(m.InoutParams)
	e.writeReceiverEffects(m.ReceiverEffects)
	e.writeStringSlice(m.ReceiverTypeParams)
}

// writeReceiverEffects emits a method's ReceiverEffects.
func (e *encoder) writeReceiverEffects(effects []transpiler.ReceiverEffect) {
	e.writeUvarint(uint64(len(effects)))
	for _, eff := range effects {
		e.writeByte(byte(eff.Kind))
		e.writeStringSlice(eff.Path)
		e.writeString(eff.Method)
	}
}

// writeBorrowSummary emits an optional BorrowSummary.
func (e *encoder) writeBorrowSummary(s *transpiler.BorrowSummary) {
	if s == nil {
		e.writeBool(false)
		return
	}
	e.writeBool(true)
	e.writeBool(s.ReceiverBorrowed)
	e.writeBool(s.ReturnsFresh)
	e.writeBoolSlice(s.BorrowedParams)
	e.writeBoolSlice(s.NonEscapingParams)
	e.writeBool(s.ClosureReceiverBorrowed)
	e.writeBool(s.ClosureReturnsFresh)
	e.writeBoolSlice(s.ClosureBorrowedParams)
}

// writeStringMethodMap emits a map[string]*MethodMetadata.
func (e *encoder) writeStringMethodMap(m map[string]*transpiler.MethodMetadata) {
	e.writeUvarint(uint64(len(m)))
	for k, v := range m {
		e.writeString(k)
		e.writeMethodMeta(v)
	}
}

func (e *encoder) writeSealedVariant(v transpiler.SealedVariant) {
	e.writeString(v.Name)
	e.writeString(v.Doc)
	e.writeSourcePos(v.Pos)
	e.writeStringSlice(v.FieldNames)
	e.writeTypeSlice(v.FieldTypes)
	e.writeStringSlice(v.GoFieldNames)
	e.writeBool(v.IsDefault)
}

func (e *encoder) writeSealedVariantSlice(s []transpiler.SealedVariant) {
	e.writeUvarint(uint64(len(s)))
	for _, v := range s {
		e.writeSealedVariant(v)
	}
}

func (e *encoder) writeTypeMeta(t *transpiler.TypeMetadata) {
	if t == nil {
		e.writeBool(false)
		return
	}
	e.writeBool(true)
	e.writeString(t.Name)
	e.writeString(t.Package)
	e.writeString(t.Doc)
	e.writeStringStringMap(t.FieldDocs)
	e.writeSourcePos(t.Pos)
	e.writeStringMethodMap(t.Methods)
	e.writeStringTypeMap(t.Fields)
	e.writeStringSlice(t.FieldNames)
	e.writeStringSourcePosMap(t.FieldPositions)
	e.writeFieldDefaults(t.FieldDefaults)
	e.writeBool(t.IsShorthand)
	e.writeBool(t.IsInterface)
	e.writeStringSlice(t.TypeParams)
	e.writeStringTypeMap(t.TypeParamConstraints)
	e.writeBoolSlice(t.ImmutFlags)
	e.writeBoolSlice(t.StoredAsDeclared)
	e.writeBool(t.IsSealed)
	e.writeSealedVariantSlice(t.SealedVariants)
	e.writeBool(t.IsOpaque)
	e.writeType(t.Underlying)
	e.writeType(t.UnderlyingBase)
	e.writeString(t.DefinedIn)
}

func (e *encoder) writeStringTypeMetaMap(m map[string]*transpiler.TypeMetadata) {
	e.writeUvarint(uint64(len(m)))
	for k, v := range m {
		e.writeString(k)
		e.writeTypeMeta(v)
	}
}

func (e *encoder) writeFuncMeta(f *transpiler.FunctionMetadata) {
	if f == nil {
		e.writeBool(false)
		return
	}
	e.writeBool(true)
	e.writeString(f.Name)
	e.writeString(f.Package)
	e.writeString(f.Doc)
	e.writeSourcePos(f.Pos)
	e.writeTypeSlice(f.ParamTypes)
	e.writeStringSlice(f.ParamNames)
	e.writeType(f.ReturnType)
	e.writeStringSlice(f.TypeParams)
	e.writeStringTypeMap(f.TypeParamConstraints)
	e.writeDefaultExprs(f.DefaultExprs)
	e.writeString(f.DefinedIn)
	e.writeBool(f.Variadic)
	e.writeTypeSlice(f.GoResults)
	e.writeBorrowSummary(f.Borrow)
	e.writeBoolSlice(f.InoutParams)
}

func (e *encoder) writeStringFuncMetaMap(m map[string]*transpiler.FunctionMetadata) {
	e.writeUvarint(uint64(len(m)))
	for k, v := range m {
		e.writeString(k)
		e.writeFuncMeta(v)
	}
}

func (e *encoder) writeStringPackageValMap(m map[string]*transpiler.PackageValMetadata) {
	e.writeUvarint(uint64(len(m)))
	for k, v := range m {
		e.writeString(k)
		if v == nil {
			e.writeBool(false)
			continue
		}
		e.writeBool(true)
		e.writeType(v.Type)
		e.writeBool(v.IsVal)
		e.writeBool(v.Certain)
		e.writeString(v.Doc)
		e.writeSourcePos(v.Pos)
		e.writeString(v.DefinedIn)
	}
}

func (e *encoder) writeCompanion(c *transpiler.CompanionObjectMetadata) {
	if c == nil {
		e.writeBool(false)
		return
	}
	e.writeBool(true)
	e.writeString(c.Name)
	e.writeString(c.Package)
	e.writeString(c.TargetType)
	e.writeUvarint(uint64(len(c.ExtractIndices)))
	for _, v := range c.ExtractIndices {
		e.writeInt32(int32(v))
	}
}

func (e *encoder) writeStringCompanionMap(m map[string]*transpiler.CompanionObjectMetadata) {
	e.writeUvarint(uint64(len(m)))
	for k, v := range m {
		e.writeString(k)
		e.writeCompanion(v)
	}
}

func (e *encoder) writeGoExports(m map[string][]string) {
	e.writeUvarint(uint64(len(m)))
	for k, v := range m {
		e.writeString(k)
		e.writeStringSlice(v)
	}
}

func (e *encoder) writeGoParam(p transpiler.GoParam) {
	e.writeString(p.Name)
	e.writeType(p.Type)
}

func (e *encoder) writeGoFuncSig(s *transpiler.GoFuncSignature) {
	if s == nil {
		e.writeBool(false)
		return
	}
	e.writeBool(true)
	e.writeUvarint(uint64(len(s.Params)))
	for _, p := range s.Params {
		e.writeGoParam(p)
	}
	e.writeTypeSlice(s.Returns)
	e.writeBool(s.IsVariadic)
	e.writeBool(s.Inexact)
	e.writeStringSlice(s.TypeParams)
	e.writeStringTypeMap(s.CoreTypes)
}

func (e *encoder) writeStringGoFuncSigMap(m map[string]*transpiler.GoFuncSignature) {
	e.writeUvarint(uint64(len(m)))
	for k, v := range m {
		e.writeString(k)
		e.writeGoFuncSig(v)
	}
}

func (e *encoder) writeGoTypeData(t *transpiler.GoTypeData) {
	if t == nil {
		e.writeBool(false)
		return
	}
	e.writeBool(true)
	e.writeString(t.Kind)
	e.writeStringTypeMap(t.Fields)
	e.writeStringSlice(t.FieldOrder)
	e.writeStringTypeMap(t.PromotedFields)
	e.writeStringGoFuncSigMap(t.Methods)
	e.writeType(t.Underlying)
	e.writeStringSlice(t.TypeParams)
	e.writeStringSet(t.PointerMethods)
	e.writeStringSet(t.ReadOnlyMethods)
	e.writeString(t.NoCopy)
	e.writeBool(t.Incomparable)
	e.writeBool(t.EmbedsComparable)
	e.writeBool(t.SelfEqual)
	e.writeType(t.CoreType)
	e.writeBool(t.NoCoreType)
	e.writeByte(byte(t.RejectsConsts))
	e.writeByte(byte(t.SatisfiedByDefaults))
	e.writeBool(t.Embeds)
}

func (e *encoder) writeStringGoTypeDataMap(m map[string]*transpiler.GoTypeData) {
	e.writeUvarint(uint64(len(m)))
	for k, v := range m {
		e.writeString(k)
		e.writeGoTypeData(v)
	}
}

func (e *encoder) writeGoTypeInfoPtr(g *transpiler.GoTypeInfo) {
	if g == nil {
		e.writeBool(false)
		return
	}
	e.writeBool(true)
	e.writeStringGoFuncSigMap(g.Functions)
	e.writeStringGoTypeDataMap(g.Types)
	e.writeStringTypeMap(g.Variables)
	e.writeStringTypeMap(g.Constants)
	e.writeStringTypeMap(g.TypeAliases)
	e.writeStringSet(g.UntypedConstants)
	e.writeStringGoTypeDataMap(g.GalaTypeMethods)
}

// -------- decoder --------

type decoder struct {
	buf []byte
	err error
}

func (d *decoder) fail(format string, args ...any) {
	if d.err == nil {
		d.err = fmt.Errorf("cache codec: "+format, args...)
	}
}

func (d *decoder) need(n int) bool {
	if d.err != nil {
		return false
	}
	if len(d.buf) < n {
		d.err = io.ErrUnexpectedEOF
		return false
	}
	return true
}

func (d *decoder) readByte() byte {
	if !d.need(1) {
		return 0
	}
	b := d.buf[0]
	d.buf = d.buf[1:]
	return b
}

func (d *decoder) readBool() bool {
	return d.readByte() == 1
}

func (d *decoder) readInt32() int32 {
	if !d.need(4) {
		return 0
	}
	v := binary.LittleEndian.Uint32(d.buf[:4])
	d.buf = d.buf[4:]
	return int32(v)
}

func (d *decoder) readUvarint() uint64 {
	if d.err != nil {
		return 0
	}
	v, n := binary.Uvarint(d.buf)
	if n <= 0 {
		d.fail("bad uvarint")
		return 0
	}
	d.buf = d.buf[n:]
	return v
}

func (d *decoder) readString() string {
	n := d.readUvarint()
	if d.err != nil {
		return ""
	}
	if !d.need(int(n)) {
		return ""
	}
	// Convert from buf bytes — copying via string() is safe and gives us
	// an independent allocation (the buf slice is held by the decoder
	// only for the duration of the call, but the caller may keep the
	// returned string alive much longer).
	s := string(d.buf[:n])
	d.buf = d.buf[n:]
	return s
}

func (d *decoder) readStringSlice() []string {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make([]string, n)
	for i := range out {
		out[i] = d.readString()
	}
	return out
}

func (d *decoder) readStringSet() map[string]bool {
	keys := d.readStringSlice()
	if len(keys) == 0 {
		return nil
	}
	out := make(map[string]bool, len(keys))
	for _, k := range keys {
		out[k] = true
	}
	return out
}

func (d *decoder) readBoolSlice() []bool {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make([]bool, n)
	for i := range out {
		out[i] = d.readBool()
	}
	return out
}

func (d *decoder) readStringStringMap() map[string]string {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make(map[string]string, n)
	for i := uint64(0); i < n; i++ {
		k := d.readString()
		v := d.readString()
		out[k] = v
	}
	return out
}

func (d *decoder) readSourcePos() transpiler.SourcePos {
	line := int(d.readInt32())
	col := int(d.readInt32())
	return transpiler.SourcePos{Line: line, Column: col}
}

func (d *decoder) readDefaultExpr() transpiler.DefaultExpr {
	def := transpiler.DefaultExpr{Text: d.readString()}
	def.Pos = d.readSourcePos()
	if d.readBool() {
		scope := &transpiler.DefaultScope{PkgPath: d.readString()}
		scope.Imports = d.readStringStringMap()
		scope.DotImports = d.readStringStringMap()
		scope.PrivateVals = d.readStringSlice()
		scope.PrivateEmbeds = d.readStringSlice()
		def.Scope = scope
	}
	return def
}

// readDefaultExprs reads a table written by writeDefaultExprs; nil when empty.
func (d *decoder) readDefaultExprs() map[int]transpiler.DefaultExpr {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make(map[int]transpiler.DefaultExpr, n)
	for i := uint64(0); i < n; i++ {
		idx := int(d.readInt32())
		out[idx] = d.readDefaultExpr()
	}
	return out
}

// readFieldDefaults reads a table written by writeFieldDefaults; nil when empty.
func (d *decoder) readFieldDefaults() map[string]transpiler.DefaultExpr {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make(map[string]transpiler.DefaultExpr, n)
	for i := uint64(0); i < n; i++ {
		name := d.readString()
		out[name] = d.readDefaultExpr()
	}
	return out
}

func (d *decoder) readStringSourcePosMap() map[string]transpiler.SourcePos {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make(map[string]transpiler.SourcePos, n)
	for i := uint64(0); i < n; i++ {
		k := d.readString()
		v := d.readSourcePos()
		out[k] = v
	}
	return out
}

func (d *decoder) readType() transpiler.Type {
	if d.err != nil {
		return nil
	}
	tag := d.readByte()
	switch tag {
	case typeTagNil:
		return nil
	case typeTagBasic:
		return transpiler.BasicType{Name: d.readString()}
	case typeTagNamed:
		pkg := d.readString()
		name := d.readString()
		ip := d.readString()
		return transpiler.NamedType{Package: pkg, Name: name, ImportPath: ip}
	case typeTagGeneric:
		base := d.readType()
		n := d.readUvarint()
		var params []transpiler.Type
		if n > 0 {
			params = make([]transpiler.Type, n)
			for i := range params {
				params[i] = d.readType()
			}
		}
		return transpiler.GenericType{Base: base, Params: params}
	case typeTagArray:
		return transpiler.ArrayType{Elem: d.readType()}
	case typeTagFixedArray:
		n := int64(d.readUvarint())
		return transpiler.ArrayType{Elem: d.readType(), Len: n, Fixed: true}
	case typeTagMap:
		k := d.readType()
		v := d.readType()
		return transpiler.MapType{Key: k, Elem: v}
	case typeTagChan:
		dir := transpiler.ChanDir(d.readUvarint())
		if dir > transpiler.ChanSend {
			d.fail("unknown channel direction %d", dir)
			return nil
		}
		return transpiler.ChanType{Elem: d.readType(), Dir: dir}
	case typeTagStruct:
		st := transpiler.StructType{Inexact: d.readBool()}
		for n := d.readUvarint(); n > 0 && d.err == nil; n-- {
			f := transpiler.StructField{Name: d.readString(), Embedded: d.readBool(), Tag: d.readString()}
			f.Type = d.readType()
			st.Fields = append(st.Fields, f)
		}
		return st
	case typeTagInterface:
		var it transpiler.InterfaceType
		for n := d.readUvarint(); n > 0 && d.err == nil; n-- {
			name := d.readString()
			ft, ok := d.readType().(transpiler.FuncType)
			if !ok {
				d.fail("interface method %s has no signature", name)
				return nil
			}
			it.Methods = append(it.Methods, transpiler.InterfaceMethod{Name: name, Type: ft})
		}
		return it
	case typeTagPointer:
		return transpiler.PointerType{Elem: d.readType()}
	case typeTagPtr:
		return transpiler.PointerType{Elem: d.readType(), NonNull: true}
	case typeTagFunc:
		np := d.readUvarint()
		var params []transpiler.Type
		if np > 0 {
			params = make([]transpiler.Type, np)
			for i := range params {
				params[i] = d.readType()
			}
		}
		nr := d.readUvarint()
		var results []transpiler.Type
		if nr > 0 {
			results = make([]transpiler.Type, nr)
			for i := range results {
				results[i] = d.readType()
			}
		}
		inout := d.readBoolSlice()
		return transpiler.FuncType{Params: params, Results: results, Inout: inout, Variadic: d.readBool()}
	case typeTagNilType:
		return transpiler.NilType{}
	case typeTagVoid:
		return transpiler.VoidType{}
	default:
		d.fail("unknown type tag %d", tag)
		return nil
	}
}

func (d *decoder) readTypeSlice() []transpiler.Type {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make([]transpiler.Type, n)
	for i := range out {
		out[i] = d.readType()
	}
	return out
}

func (d *decoder) readStringTypeMap() map[string]transpiler.Type {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make(map[string]transpiler.Type, n)
	for i := uint64(0); i < n; i++ {
		k := d.readString()
		v := d.readType()
		out[k] = v
	}
	return out
}

func (d *decoder) readMethodMeta() *transpiler.MethodMetadata {
	if !d.readBool() {
		return nil
	}
	m := &transpiler.MethodMetadata{}
	m.Name = d.readString()
	m.Package = d.readString()
	m.Doc = d.readString()
	m.Pos = d.readSourcePos()
	m.ParamTypes = d.readTypeSlice()
	m.ParamNames = d.readStringSlice()
	m.ReturnType = d.readType()
	m.TypeParams = d.readStringSlice()
	m.TypeParamConstraints = d.readStringTypeMap()
	m.DefaultExprs = d.readDefaultExprs()
	m.ReceiverName = d.readString()
	m.IsGeneric = d.readBool()
	m.DefinedIn = d.readString()
	m.PointerReceiver = d.readBool()
	m.PtrReceiver = d.readBool()
	m.Variadic = d.readBool()
	m.GoDeclared = d.readBool()
	m.OfTypeDecl = d.readBool()
	m.GoResults = d.readTypeSlice()
	m.Borrow = d.readBorrowSummary()
	m.InoutReceiver = d.readBool()
	m.InoutParams = d.readBoolSlice()
	m.ReceiverEffects = d.readReceiverEffects()
	m.ReceiverTypeParams = d.readStringSlice()
	return m
}

// readBorrowSummary reads what writeBorrowSummary wrote.
func (d *decoder) readBorrowSummary() *transpiler.BorrowSummary {
	if !d.readBool() {
		return nil
	}
	s := &transpiler.BorrowSummary{ReceiverBorrowed: d.readBool(), ReturnsFresh: d.readBool()}
	s.BorrowedParams = d.readBoolSlice()
	s.NonEscapingParams = d.readBoolSlice()
	s.ClosureReceiverBorrowed = d.readBool()
	s.ClosureReturnsFresh = d.readBool()
	s.ClosureBorrowedParams = d.readBoolSlice()
	return s
}

func (d *decoder) readReceiverEffects() []transpiler.ReceiverEffect {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make([]transpiler.ReceiverEffect, 0, n)
	for i := uint64(0); i < n && d.err == nil; i++ {
		var eff transpiler.ReceiverEffect
		eff.Kind = transpiler.ReceiverEffectKind(d.readByte())
		eff.Path = d.readStringSlice()
		eff.Method = d.readString()
		out = append(out, eff)
	}
	return out
}

func (d *decoder) readStringMethodMap() map[string]*transpiler.MethodMetadata {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make(map[string]*transpiler.MethodMetadata, n)
	for i := uint64(0); i < n; i++ {
		k := d.readString()
		v := d.readMethodMeta()
		out[k] = v
	}
	return out
}

func (d *decoder) readSealedVariantSlice() []transpiler.SealedVariant {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make([]transpiler.SealedVariant, n)
	for i := range out {
		out[i].Name = d.readString()
		out[i].Doc = d.readString()
		out[i].Pos = d.readSourcePos()
		out[i].FieldNames = d.readStringSlice()
		out[i].FieldTypes = d.readTypeSlice()
		out[i].GoFieldNames = d.readStringSlice()
		out[i].IsDefault = d.readBool()
	}
	return out
}

func (d *decoder) readTypeMeta() *transpiler.TypeMetadata {
	if !d.readBool() {
		return nil
	}
	t := &transpiler.TypeMetadata{}
	t.Name = d.readString()
	t.Package = d.readString()
	t.Doc = d.readString()
	t.FieldDocs = d.readStringStringMap()
	t.Pos = d.readSourcePos()
	t.Methods = d.readStringMethodMap()
	t.Fields = d.readStringTypeMap()
	t.FieldNames = d.readStringSlice()
	t.FieldPositions = d.readStringSourcePosMap()
	t.FieldDefaults = d.readFieldDefaults()
	t.IsShorthand = d.readBool()
	t.IsInterface = d.readBool()
	t.TypeParams = d.readStringSlice()
	t.TypeParamConstraints = d.readStringTypeMap()
	t.ImmutFlags = d.readBoolSlice()
	t.StoredAsDeclared = d.readBoolSlice()
	t.IsSealed = d.readBool()
	t.SealedVariants = d.readSealedVariantSlice()
	t.IsOpaque = d.readBool()
	t.Underlying = d.readType()
	t.UnderlyingBase = d.readType()
	t.DefinedIn = d.readString()
	return t
}

func (d *decoder) readStringTypeMetaMap() map[string]*transpiler.TypeMetadata {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make(map[string]*transpiler.TypeMetadata, n)
	for i := uint64(0); i < n; i++ {
		k := d.readString()
		v := d.readTypeMeta()
		out[k] = v
	}
	return out
}

func (d *decoder) readFuncMeta() *transpiler.FunctionMetadata {
	if !d.readBool() {
		return nil
	}
	f := &transpiler.FunctionMetadata{}
	f.Name = d.readString()
	f.Package = d.readString()
	f.Doc = d.readString()
	f.Pos = d.readSourcePos()
	f.ParamTypes = d.readTypeSlice()
	f.ParamNames = d.readStringSlice()
	f.ReturnType = d.readType()
	f.TypeParams = d.readStringSlice()
	f.TypeParamConstraints = d.readStringTypeMap()
	f.DefaultExprs = d.readDefaultExprs()
	f.DefinedIn = d.readString()
	f.Variadic = d.readBool()
	f.GoResults = d.readTypeSlice()
	f.Borrow = d.readBorrowSummary()
	f.InoutParams = d.readBoolSlice()
	return f
}

func (d *decoder) readStringFuncMetaMap() map[string]*transpiler.FunctionMetadata {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make(map[string]*transpiler.FunctionMetadata, n)
	for i := uint64(0); i < n; i++ {
		k := d.readString()
		v := d.readFuncMeta()
		out[k] = v
	}
	return out
}

func (d *decoder) readStringPackageValMap() map[string]*transpiler.PackageValMetadata {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make(map[string]*transpiler.PackageValMetadata, n)
	for i := uint64(0); i < n; i++ {
		k := d.readString()
		if !d.readBool() {
			out[k] = nil
			continue
		}
		v := &transpiler.PackageValMetadata{}
		v.Name = k
		v.Type = d.readType()
		v.IsVal = d.readBool()
		v.Certain = d.readBool()
		v.Doc = d.readString()
		v.Pos = d.readSourcePos()
		v.DefinedIn = d.readString()
		out[k] = v
	}
	return out
}

func (d *decoder) readCompanion() *transpiler.CompanionObjectMetadata {
	if !d.readBool() {
		return nil
	}
	c := &transpiler.CompanionObjectMetadata{}
	c.Name = d.readString()
	c.Package = d.readString()
	c.TargetType = d.readString()
	n := d.readUvarint()
	if n > 0 {
		c.ExtractIndices = make([]int, n)
		for i := range c.ExtractIndices {
			c.ExtractIndices[i] = int(d.readInt32())
		}
	}
	return c
}

func (d *decoder) readStringCompanionMap() map[string]*transpiler.CompanionObjectMetadata {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make(map[string]*transpiler.CompanionObjectMetadata, n)
	for i := uint64(0); i < n; i++ {
		k := d.readString()
		v := d.readCompanion()
		out[k] = v
	}
	return out
}

func (d *decoder) readGoExports() map[string][]string {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make(map[string][]string, n)
	for i := uint64(0); i < n; i++ {
		k := d.readString()
		v := d.readStringSlice()
		out[k] = v
	}
	return out
}

func (d *decoder) readGoFuncSig() *transpiler.GoFuncSignature {
	if !d.readBool() {
		return nil
	}
	s := &transpiler.GoFuncSignature{}
	np := d.readUvarint()
	if np > 0 {
		s.Params = make([]transpiler.GoParam, np)
		for i := range s.Params {
			s.Params[i].Name = d.readString()
			s.Params[i].Type = d.readType()
		}
	}
	s.Returns = d.readTypeSlice()
	s.IsVariadic = d.readBool()
	s.Inexact = d.readBool()
	s.TypeParams = d.readStringSlice()
	s.CoreTypes = d.readStringTypeMap()
	return s
}

func (d *decoder) readStringGoFuncSigMap() map[string]*transpiler.GoFuncSignature {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make(map[string]*transpiler.GoFuncSignature, n)
	for i := uint64(0); i < n; i++ {
		k := d.readString()
		v := d.readGoFuncSig()
		out[k] = v
	}
	return out
}

func (d *decoder) readGoTypeData() *transpiler.GoTypeData {
	if !d.readBool() {
		return nil
	}
	t := &transpiler.GoTypeData{}
	t.Kind = d.readString()
	t.Fields = d.readStringTypeMap()
	t.FieldOrder = d.readStringSlice()
	t.PromotedFields = d.readStringTypeMap()
	t.Methods = d.readStringGoFuncSigMap()
	t.Underlying = d.readType()
	t.TypeParams = d.readStringSlice()
	t.PointerMethods = d.readStringSet()
	t.ReadOnlyMethods = d.readStringSet()
	t.NoCopy = d.readString()
	t.Incomparable = d.readBool()
	t.EmbedsComparable = d.readBool()
	t.SelfEqual = d.readBool()
	t.CoreType = d.readType()
	t.NoCoreType = d.readBool()
	t.RejectsConsts = transpiler.ConstKinds(d.readByte())
	t.SatisfiedByDefaults = transpiler.ConstDefaults(d.readByte())
	t.Embeds = d.readBool()
	return t
}

func (d *decoder) readStringGoTypeDataMap() map[string]*transpiler.GoTypeData {
	n := d.readUvarint()
	if d.err != nil || n == 0 {
		return nil
	}
	out := make(map[string]*transpiler.GoTypeData, n)
	for i := uint64(0); i < n; i++ {
		k := d.readString()
		v := d.readGoTypeData()
		out[k] = v
	}
	return out
}

func (d *decoder) readGoTypeInfoPtr() *transpiler.GoTypeInfo {
	if !d.readBool() {
		return nil
	}
	g := transpiler.NewGoTypeInfo()
	g.Functions = d.readStringGoFuncSigMap()
	if g.Functions == nil {
		g.Functions = make(map[string]*transpiler.GoFuncSignature)
	}
	g.Types = d.readStringGoTypeDataMap()
	if g.Types == nil {
		g.Types = make(map[string]*transpiler.GoTypeData)
	}
	g.Variables = d.readStringTypeMap()
	if g.Variables == nil {
		g.Variables = make(map[string]transpiler.Type)
	}
	g.Constants = d.readStringTypeMap()
	if g.Constants == nil {
		g.Constants = make(map[string]transpiler.Type)
	}
	g.TypeAliases = d.readStringTypeMap()
	if g.TypeAliases == nil {
		g.TypeAliases = make(map[string]transpiler.Type)
	}
	if untyped := d.readStringSet(); untyped != nil {
		g.UntypedConstants = untyped
	}
	if methods := d.readStringGoTypeDataMap(); methods != nil {
		g.GalaTypeMethods = methods
	}
	return g
}
