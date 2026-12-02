package schema

func (c *compiler) compileWildcardParticle(ctx *schemaSetDocument, n *schemaNode) (contentParticle, error) {
	id, err := c.compileWildcard(ctx, n)
	if err != nil {
		return contentParticle{}, err
	}
	occurs, err := particleOccurrence(n)
	if err != nil {
		return contentParticle{}, err
	}
	return wildcardParticle(id, occurs), nil
}

func (c *compiler) compileWildcard(ctx *schemaSetDocument, n *schemaNode) (WildcardID, error) {
	source, err := requiredSemanticSource[*schemaWildcardSource](n)
	if err != nil {
		return NoWildcard, err
	}
	w, err := newWildcardRuntime(newNameInterner(&c.rt.Names), source.Namespace, source.ProcessContents, ctx.effectiveTargetNS)
	if err != nil {
		return NoWildcard, withSchemaCompileLocation(n, err)
	}
	return c.appendWildcard(w)
}
