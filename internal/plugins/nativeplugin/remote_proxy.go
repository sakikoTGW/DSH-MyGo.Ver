package nativeplugin

import (
	"context"
	"errors"

	"github.com/dop251/goja"
)

type nativeRemoteRoot struct {
	runtime   *Runtime
	vm        *goja.Runtime
	callerCtx *goja.Object
	callHost  goja.Value
	helpers   *nativeRemoteHelpers
}
type nativeRemoteNamespace struct {
	runtime   *Runtime
	vm        *goja.Runtime
	callerCtx *goja.Object
	namespace string
	root      *nativeRemoteRoot
}

func (r *Runtime) remoteProxy(vm *goja.Runtime, callerCtx *goja.Object) goja.Value {
	installRemoteAbortComposition(vm)
	callHost := func(method string, payload any) (goja.Value, error) {
		value, err := r.HostCall(method, payload)
		if err != nil {
			return nil, err
		}
		return nativeWireValue(vm, value)
	}
	return vm.NewDynamicObject(&nativeRemoteRoot{runtime: r, vm: vm, callerCtx: callerCtx, callHost: vm.ToValue(callHost)})
}
func (root *nativeRemoteRoot) Get(name string) goja.Value {
	switch name {
	case "call", "hostCall":
		return root.callHost
	case "$stream":
		return root.streamFactory()
	case "then":
		return goja.Undefined()
	default:
		return root.vm.NewDynamicObject(&nativeRemoteNamespace{runtime: root.runtime, vm: root.vm, callerCtx: root.callerCtx, namespace: name, root: root})
	}
}
func (*nativeRemoteRoot) Set(string, goja.Value) bool { return false }
func (*nativeRemoteRoot) Has(name string) bool        { return name != "then" }
func (*nativeRemoteRoot) Delete(string) bool          { return false }
func (*nativeRemoteRoot) Keys() []string              { return nil }
func (namespace *nativeRemoteNamespace) Get(method string) goja.Value {
	if method == "then" {
		return goja.Undefined()
	}
	return namespace.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return namespace.runtime.remoteInvoke(namespace.vm, namespace.callerCtx, namespace.namespace, method, call.Arguments, namespace.root.helpers)
	})
}
func (*nativeRemoteNamespace) Set(string, goja.Value) bool { return false }
func (*nativeRemoteNamespace) Has(string) bool             { return true }
func (*nativeRemoteNamespace) Delete(string) bool          { return false }
func (*nativeRemoteNamespace) Keys() []string              { return nil }

// The public return type depends on the descriptor: a stream handle is neither
// thenable nor a RemoteResult. This bounded registry-only read is synchronous;
// all invocation I/O and Context projection remain off the owner lane.
func (r *Runtime) remoteInvoke(vm *goja.Runtime, callerCtx *goja.Object, namespace, method string, values []goja.Value, helpers *nativeRemoteHelpers) goja.Value {
	value, err := r.HostCall("remote.describe", map[string]any{"namespace": namespace, "method": method})
	if err != nil {
		return remoteFailurePromise(vm, err)
	}
	description, err := nativeWireValue(vm, value)
	if err != nil {
		return remoteFailurePromise(vm, err)
	}
	if code, message, details, failed := remoteFailureEnvelope(vm, description); failed {
		return remoteFailureFieldsPromise(vm, code, message, details)
	}
	metadata, ok := description.(*goja.Object)
	if !ok {
		return remoteFailureFieldsPromise(vm, "gateway/result-invalid", "Remote descriptor response is not an object", nil)
	}
	mode := metadata.Get("mode")
	streamMode := sessionsPresent(mode)
	assemblyFailure := func(code, message string, details any) goja.Value {
		if streamMode {
			panic(vm.NewTypeError(message))
		}
		return remoteFailureFieldsPromise(vm, code, message, details)
	}
	count := int(metadata.Get("argumentCount").ToInteger())
	minimum := count
	if value := metadata.Get("minimumArgumentCount"); sessionsPresent(value) {
		minimum = int(value.ToInteger())
	}
	if minimum < 0 || minimum > count {
		return assemblyFailure("gateway/result-invalid", "Remote descriptor has invalid argument bounds", nil)
	}
	hasSignal := metadata.Get("cancellation").ToBoolean() && len(values) == count+1
	argumentValues := values
	var signal goja.Value
	if hasSignal {
		signal = values[count]
		argumentValues = values[:count]
	}
	if len(argumentValues) < minimum || len(argumentValues) > count {
		return assemblyFailure("gateway/arguments-invalid", "Remote method received an unexpected argument count", map[string]any{"endpoint": namespace + "/" + method, "minimum": minimum, "expected": count, "actual": len(values)})
	}
	// Explicit undefined optional tails are omitted on the JSON wire. Null is
	// retained and validated by the official descriptor, never treated as absent.
	for len(argumentValues) > minimum && goja.IsUndefined(argumentValues[len(argumentValues)-1]) {
		argumentValues = argumentValues[:len(argumentValues)-1]
	}
	contextName := ""
	if contextValue := metadata.Get("context"); sessionsPresent(contextValue) {
		contextName = contextValue.String()
	}
	invocation, err := r.remoteInvocation(vm, callerCtx, signal, contextName)
	if err != nil {
		code, message, details := remoteFailure(err)
		return assemblyFailure(code, message, details)
	}
	args := make([]any, len(argumentValues))
	for index := range args {
		args[index] = exportValue(argumentValues[index])
	}
	payload := map[string]any{"namespace": namespace, "method": method, "args": args}
	var identityWork func() (any, error)
	if contextName != "" {
		identityWork, err = r.contextIdentityWork(vm, callerCtx, contextName, invocation.ctx)
		if err != nil {
			invocation.finish()
			return assemblyFailure("gateway/context-failed", err.Error(), map[string]any{"context": contextName, "endpoint": namespace + "/" + method})
		}
	}
	if streamMode {
		if mode.String() != "stream" {
			invocation.finish()
			return remoteFailureFieldsPromise(vm, "gateway/signature-invalid", "Remote mode is unsupported", nil)
		}
		return r.remoteStreamHandle(vm, invocation, payload, contextName, identityWork, helpers)
	}
	promise, resolve, _ := vm.NewPromise()
	host := r.logic.(*gojaHost)
	// Preserve the caller owner turn before projection enters another owner queue.
	host.queueCompletion(func() {
		host.scheduleHostCall(func() (any, error) {
			if identityWork != nil {
				identity, err := identityWork()
				if err != nil {
					return nil, err
				}
				payload["context"] = map[string]any{"name": contextName, "identity": identity}
			}
			if err := invocation.ctx.Err(); err != nil {
				return nil, err
			}
			if r.options.Host.HostCallContext != nil {
				return r.options.Host.HostCallContext(invocation.ctx, "remote.invoke", payload)
			}
			return r.HostCall("remote.invoke", payload)
		}, func(value any, err error) {
			defer invocation.finish()
			if invocation.ctx.Err() != nil {
				err = invocation.ctx.Err()
			}
			result := vm.NewObject()
			if err == nil {
				wireValue, wireErr := nativeWireValue(vm, value)
				if wireErr != nil {
					err = wireErr
				} else if code, message, details, failed := remoteFailureEnvelope(vm, wireValue); failed {
					setRemoteFailure(vm, result, code, message, details)
					_ = resolve(result)
					return
				} else {
					_ = result.Set("ok", true)
					_ = result.Set("value", wireValue)
				}
			}
			if err != nil {
				code, message, details := remoteFailure(err)
				if invocation.hasAbortReason {
					code = "gateway/cancelled"
					message = "client api: Remote invocation \"" + namespace + "/" + method + "\" was aborted"
				}
				setRemoteFailure(vm, result, code, message, details)
				if invocation.hasAbortReason {
					failure := result.Get("error").ToObject(vm)
					_ = failure.DefineDataProperty("cause", invocation.abortReason, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
				}
			}
			_ = resolve(result)
		})
	})
	return vm.ToValue(promise)
}
func remoteFailurePromise(vm *goja.Runtime, err error) goja.Value {
	code, message, details := remoteFailure(err)
	return remoteFailureFieldsPromise(vm, code, message, details)
}
func remoteFailureFieldsPromise(vm *goja.Runtime, code, message string, details any) goja.Value {
	promise, resolve, _ := vm.NewPromise()
	result := vm.NewObject()
	setRemoteFailure(vm, result, code, message, details)
	_ = resolve(result)
	return vm.ToValue(promise)
}

func remoteFailureEnvelope(vm *goja.Runtime, value goja.Value) (string, string, any, bool) {
	object, ok := value.(*goja.Object)
	if !ok {
		return "", "", nil, false
	}
	marker := object.Get("__dshRemoteFailure")
	if marker == nil || !marker.ToBoolean() {
		return "", "", nil, false
	}
	failure := object.Get("error")
	if failure == nil || goja.IsNull(failure) || goja.IsUndefined(failure) {
		return "gateway/internal", "Remote call failed", map[string]any{}, true
	}
	details := failure.ToObject(vm).Get("details")
	var exportedDetails any
	if details != nil && !goja.IsUndefined(details) && !goja.IsNull(details) {
		exportedDetails = exportValue(details)
	}
	code := failure.ToObject(vm).Get("code").String()
	message := failure.ToObject(vm).Get("message").String()
	if code == "" {
		code = "gateway/internal"
	}
	return code, message, exportedDetails, true
}

func setRemoteFailure(vm *goja.Runtime, result *goja.Object, code, message string, details any) {
	_ = result.Set("ok", false)
	failure := vm.NewGoError(errors.New(message)).ToObject(vm)
	_ = failure.Set("name", "RemoteError")
	_ = failure.Set("isDSHRemoteError", true)
	_ = failure.Set("code", code)
	wireDetails, err := nativeWireValue(vm, details)
	if err == nil {
		_ = failure.Set("details", wireDetails)
	}
	_ = result.Set("error", failure)
}

func remoteFailure(err error) (string, string, any) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "gateway/cancelled", err.Error(), map[string]any{}
	}
	var source interface {
		RemoteFailure() (string, string, any)
	}
	if errors.As(err, &source) {
		code, message, details := source.RemoteFailure()
		if code != "" {
			return code, message, details
		}
	}
	return "gateway/internal", err.Error(), map[string]any{}
}
