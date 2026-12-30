// Process Display - a panel readout of a scaled register: the number shown is the tag's value times 'scale'.
// (The Digital Display it is copied from shows the raw integer.)
definePart({
  params: {
    text: { type: 'string', default: 'VALUE', label: 'Legend', desc: 'Text on the legend plate above the readout.' },
    scale: { type: 'number', default: 1, min: 0.0001, max: 1000, step: 0.0001, label: 'Scale', desc: 'The register is multiplied by this before it is shown.' },
    decimals: { type: 'number', default: 0, min: 0, max: 3, step: 1, label: 'Decimals', desc: 'Digits shown after the point.' },
    tag: { type: 'tag', dir: 'in', stType: 'INT', default: '', label: 'Value tag (the number shown)', group: 'Comms', desc: 'The program output whose value is shown.' },
  },
  step(ctx) {
    const v = ctx.params.tag ? ctx.readNumber(ctx.params.tag) * ctx.params.scale : 0
    const d = Math.max(0, Math.min(3, Math.round(ctx.params.decimals || 0)))
    ctx.display('value', Number.isFinite(v) ? v.toFixed(d) : '----')
  },
})
