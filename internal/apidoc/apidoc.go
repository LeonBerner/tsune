// Package apidoc describes the public API that this program is built with.
package apidoc

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

const packagePrefix = "tsune.v1."

type API struct {
	Services []Service `json:"services"`
	Methods  []Method  `json:"methods"`
	Messages []Message `json:"messages"`
	Enums    []Enum    `json:"enums"`
}

type Service struct {
	Name    string `json:"name"`
	Comment string `json:"comment"`
}

type Method struct {
	Name            string `json:"name"`
	Path            string `json:"path"`
	Access          string `json:"access"`
	ForgePermission string `json:"forgePermission"`
	Request         string `json:"request"`
	Response        string `json:"response"`
	Stream          bool   `json:"stream"`
	Comment         string `json:"comment"`
}

type Message struct {
	Name    string  `json:"name"`
	Comment string  `json:"comment"`
	Fields  []Field `json:"fields"`
	Oneofs  []Oneof `json:"oneofs"`
}

type Field struct {
	Name      string `json:"name"`
	ProtoName string `json:"protoName"`
	Type      string `json:"type"`
	Repeated  bool   `json:"repeated"`
	Optional  bool   `json:"optional"`
	Comment   string `json:"comment"`
}

type Oneof struct {
	Name    string   `json:"name"`
	Fields  []string `json:"fields"`
	Comment string   `json:"comment"`
}

type Enum struct {
	Name    string  `json:"name"`
	Comment string  `json:"comment"`
	Values  []Value `json:"values"`
}

type Value struct {
	Name    string `json:"name"`
	Number  int32  `json:"number"`
	Comment string `json:"comment"`
}

func (s Service) fullName() string { return s.Name }
func (m Method) fullName() string  { return m.Name }
func (m Message) fullName() string { return m.Name }
func (e Enum) fullName() string    { return e.Name }

func Read() (API, error) {
	var files []protoreflect.FileDescriptor
	protoregistry.GlobalFiles.RangeFilesByPackage(protoreflect.FullName(strings.TrimSuffix(packagePrefix, ".")), func(file protoreflect.FileDescriptor) bool {
		files = append(files, file)
		return true
	})
	slices.SortFunc(files, func(a, b protoreflect.FileDescriptor) int { return strings.Compare(a.Path(), b.Path()) })
	var api API
	for _, file := range files {
		source, err := tsunev1.Source.ReadFile(path.Base(file.Path()))
		if err != nil {
			return API{}, fmt.Errorf("read the comments of the API: %w", err)
		}
		reader := fileReader{commentsOf(string(source))}
		for service := range each(file.Services()) {
			reader.addService(&api, service)
		}
		reader.addTypes(&api, file)
	}
	return api, nil
}

type fileReader struct{ comments map[string]string }

// commentOn takes the parent apart, because the full name of a value has no enum, and that of a field has no oneof.
func (r fileReader) commentOn(parent, declared protoreflect.Descriptor) string {
	return r.comments[ShortName(string(parent.FullName()))+"."+string(declared.Name())]
}

func (r fileReader) comment(declared protoreflect.Descriptor) string {
	return r.comments[ShortName(string(declared.FullName()))]
}

func (r fileReader) addService(api *API, service protoreflect.ServiceDescriptor) {
	name := string(service.FullName())
	api.Services = append(api.Services, Service{Name: name, Comment: r.comment(service)})
	for method := range each(service.Methods()) {
		api.Methods = append(api.Methods, Method{
			Name:            string(method.FullName()),
			Path:            "/api/" + name + "/" + string(method.Name()),
			Access:          proto.GetExtension(method.Options(), tsunev1.E_Access).(tsunev1.Access).String(),
			ForgePermission: proto.GetExtension(method.Options(), tsunev1.E_ForgePermission).(tsunev1.ForgePermission).String(),
			Request:         string(method.Input().FullName()),
			Response:        string(method.Output().FullName()),
			Stream:          method.IsStreamingServer() || method.IsStreamingClient(),
			Comment:         r.comment(method),
		})
	}
}

func (r fileReader) addTypes(api *API, scope interface {
	Messages() protoreflect.MessageDescriptors
	Enums() protoreflect.EnumDescriptors
}) {
	for message := range each(scope.Messages()) {
		if message.IsMapEntry() {
			continue
		}
		api.Messages = append(api.Messages, r.message(message))
		r.addTypes(api, message)
	}
	for enum := range each(scope.Enums()) {
		values := []Value{}
		for value := range each(enum.Values()) {
			values = append(values, Value{string(value.Name()), int32(value.Number()), r.commentOn(enum, value)})
		}
		api.Enums = append(api.Enums, Enum{string(enum.FullName()), r.comment(enum), values})
	}
}

func (r fileReader) message(message protoreflect.MessageDescriptor) Message {
	described := Message{Name: string(message.FullName()), Comment: r.comment(message), Fields: []Field{}, Oneofs: []Oneof{}}
	for field := range each(message.Fields()) {
		comment := r.comment(field)
		if oneof := field.ContainingOneof(); oneof != nil && !oneof.IsSynthetic() {
			comment = r.commentOn(oneof, field)
		}
		described.Fields = append(described.Fields, Field{
			Name:      field.JSONName(),
			ProtoName: string(field.Name()),
			Type:      typeOf(field),
			Repeated:  field.IsList(),
			Optional:  field.HasOptionalKeyword(),
			Comment:   comment,
		})
	}
	for oneof := range each(message.Oneofs()) {
		if oneof.IsSynthetic() {
			continue
		}
		var fields []string
		for field := range each(oneof.Fields()) {
			fields = append(fields, field.JSONName())
		}
		described.Oneofs = append(described.Oneofs, Oneof{string(oneof.Name()), fields, r.comment(oneof)})
	}
	return described
}

func typeOf(field protoreflect.FieldDescriptor) string {
	switch {
	case field.IsMap():
		return "map<" + typeOf(field.MapKey()) + ", " + typeOf(field.MapValue()) + ">"
	case field.Message() != nil:
		return string(field.Message().FullName())
	case field.Enum() != nil:
		return string(field.Enum().FullName())
	}
	return field.Kind().String()
}

func each[D any](list interface {
	Len() int
	Get(int) D
}) func(func(D) bool) {
	return func(yield func(D) bool) {
		for i := range list.Len() {
			if !yield(list.Get(i)) {
				return
			}
		}
	}
}
