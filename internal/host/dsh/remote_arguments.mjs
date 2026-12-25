function invalid(code, message) {
  throw Object.assign(new Error(message), { code });
}

function projectionOf(descriptor) {
  if (descriptor.invocation.kind === "context") {
    return { name: descriptor.invocation.context, wire: descriptor.invocation.wire };
  }
  if (descriptor.scope !== undefined) {
    return { name: descriptor.scope.context, wire: descriptor.scope.wire, parameter: descriptor.scope.wire };
  }
}

export function remoteArgumentDescription(descriptor) {
  const projection = projectionOf(descriptor);
  const parameters = descriptor.parameters.filter(parameter => projection?.parameter === undefined || parameter.wire !== projection.parameter);
  let minimumArgumentCount = 0;
  for (let index = 0; index < parameters.length; index++) {
    if (parameters[index].acceptsUndefined !== true) minimumArgumentCount = index + 1;
  }
  return {
    context: projection?.name ?? null,
    mode: descriptor.mode ?? null,
    argumentCount: parameters.length,
    minimumArgumentCount,
    cancellation: descriptor.cancellation !== undefined,
  };
}

// Undefined optional tails are absent properties on the Gateway wire object.
// Null is a supplied value: only the official parameter codec may accept it.
export function projectRemoteArguments(descriptor, envelope, stream = false) {
  const { namespace, method, args } = envelope;
  const endpoint = `${namespace}/${method}`;
  if ((descriptor.mode !== undefined) !== stream) invalid("gateway/signature-invalid", `Remote ${endpoint} requires its declared carrier`);
  const projection = projectionOf(descriptor);
  let identity;
  if (projection !== undefined) {
    if (envelope.context?.name !== projection.name || envelope.context.identity === undefined) {
      invalid("gateway/context-unavailable", `Remote method ${endpoint} requires Context ${projection.name}`);
    }
    identity = envelope.context.identity;
  } else if (envelope.context !== undefined) {
    invalid("gateway/signature-invalid", `Remote method ${endpoint} does not accept a Context identity`);
  }
  const wireArgs = Object.create(null);
  let valueIndex = 0;
  for (const parameter of descriptor.parameters) {
    if (projection?.parameter !== undefined && projection.parameter === parameter.wire) {
      wireArgs[parameter.wire] = identity;
      continue;
    }
    const value = args[valueIndex++];
    if (value === undefined) {
      if (parameter.acceptsUndefined !== true) invalid("gateway/arguments-invalid", `Remote method ${endpoint} is missing ${parameter.name}`);
    } else {
      wireArgs[parameter.wire ?? parameter.name] = value;
    }
  }
  if (args.length > valueIndex) invalid("gateway/arguments-invalid", `Remote method ${endpoint} received unexpected arguments`);
  if (descriptor.invocation.kind === "context") wireArgs[descriptor.invocation.wire] = identity;
  return { namespace, method, args: wireArgs };
}
