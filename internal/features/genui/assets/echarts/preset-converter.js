/* Preset/appearance conversion from dsh-genui EChartNode.tsx, MIT; see LICENSE-dsh-genui. */
var SERIES_FALLBACK = ['#679efe', '#4ed17e', '#f5b83d', '#f2707a', '#8b7ff0', '#3fc7d4', '#b7c8fe', '#9aa3b2'];
var CHART_COLORS = SERIES_FALLBACK.map(function () { return ''; });
var __nativeTheme;
function themeColors() { return __nativeTheme; }
function readToken(name, fallback) { return fallback; }
function obj(value) { return value && typeof value === 'object' && !Array.isArray(value) ? value : null; }
function presetOption(node, el) {
    var _a, _b, _c, _d, _e, _f, _g, _h, _j, _k;
    const t = themeColors(el);
    // Each palette slot carries its own fallback hue: if the host lacks the
    // static tokens, series must still be distinguishable (the old code fell
    // back to the accent for every slot, so every chart came out one colour).
    const colors = node.palette !== undefined && node.palette.length > 0
        ? [...node.palette]
        : CHART_COLORS.map((c, i) => readToken(c.replace('var(', '').replace(')', ''), SERIES_FALLBACK[i % SERIES_FALLBACK.length], el));
    // 坐标轴预设保留空位置；独立图形省略缺失值，同时保留真实零值。
    const independentMarks = ['wordCloud', 'pie', 'gauge', 'funnel', 'treemap'].includes((_a = node.preset) !== null && _a !== void 0 ? _a : '');
    const data = ((_b = node.data) !== null && _b !== void 0 ? _b : []).filter(d => !independentMarks || typeof d.value === 'number' && Number.isFinite(d.value));
    const series = node.series;
    // Shared tooltip base: renderMode 'richText' prevents ECharts from writing
    // tooltip content via innerHTML — labels/formatters are model output and
    // must never reach the HTML parser.
    const tt = (extra = {}) => (Object.assign({ renderMode: 'richText', backgroundColor: t.bgLayer1, borderColor: t.border, textStyle: { color: t.labelPrimary, fontSize: t.fontData * 14 / 12 } }, extra));
    const base = {
        color: colors,
        textStyle: { color: t.labelSecondary, fontFamily: 'inherit', fontSize: t.fontData },
        backgroundColor: 'transparent',
        grid: { left: 48, right: 16, top: 24, bottom: 32 },
        tooltip: tt({ trigger: 'item' }),
    };
    switch (node.preset) {
        case 'wordCloud': {
            return Object.assign(Object.assign({}, base), { series: [{
                        type: 'wordCloud',
                        sizeRange: [t.fontData * 16 / 12, t.fontData * 64 / 12],
                        rotationRange: [0, 0],
                        gridSize: 8,
                        textStyle: { fontFamily: 'sans-serif' },
                        data: data.map((d, i) => ({ name: d.label, value: d.value, textStyle: { color: colors[i % colors.length] } })),
                    }] });
        }
        case 'pie': {
            return Object.assign(Object.assign({}, base), { tooltip: tt({ trigger: 'item', formatter: '{b}: {c} ({d}%)' }), legend: { bottom: 0, textStyle: { color: t.labelTertiary, fontSize: t.fontData } }, series: [{
                        type: 'pie',
                        radius: ['40%', '70%'],
                        avoidLabelOverlap: true,
                        itemStyle: { borderRadius: 6, borderColor: t.bgLayer1, borderWidth: 2 },
                        label: { color: t.labelSecondary, fontSize: t.fontData },
                        data: data.map(d => ({ name: d.label, value: d.value })),
                    }] });
        }
        case 'scatter': {
            // xAxis is 'category' so string labels (e.g. 「一月」) render correctly;
            // the previous `type: 'value'` xAxis could not plot non-numeric labels.
            return Object.assign(Object.assign({}, base), { tooltip: tt({ trigger: 'item' }), xAxis: { type: 'category', data: data.map(d => d.label), axisLine: { lineStyle: { color: t.border } }, axisLabel: { color: t.labelTertiary, fontSize: t.fontData }, splitLine: { lineStyle: { color: t.border, opacity: 0.5 } } }, yAxis: { type: 'value', axisLine: { lineStyle: { color: t.border } }, axisLabel: { color: t.labelTertiary, fontSize: t.fontData }, splitLine: { lineStyle: { color: t.border, opacity: 0.5 } } }, series: [{
                        type: 'scatter',
                        symbolSize: 10,
                        data: data.map(d => d.value),
                    }] });
        }
        case 'area': {
            return Object.assign(Object.assign({}, base), { tooltip: tt({ trigger: 'axis' }), xAxis: { type: 'category', data: data.map(d => d.label), axisLine: { lineStyle: { color: t.border } }, axisLabel: { color: t.labelTertiary, fontSize: t.fontData } }, yAxis: { type: 'value', axisLine: { lineStyle: { color: t.border } }, axisLabel: { color: t.labelTertiary, fontSize: t.fontData }, splitLine: { lineStyle: { color: t.border, opacity: 0.5 } } }, series: (series !== null && series !== void 0 ? series : [{ label: '', data }]).map((s, i) => (Object.assign({ name: s.label, type: 'line', smooth: true, areaStyle: { opacity: 0.15 }, data: s.data.map(d => d.value) }, optItemStyleColor(s.color, i, series)))), legend: series !== undefined ? { bottom: 0, textStyle: { color: t.labelTertiary, fontSize: t.fontData } } : undefined });
        }
        case 'line': {
            return Object.assign(Object.assign({}, base), { tooltip: tt({ trigger: 'axis' }), xAxis: { type: 'category', data: data.map(d => d.label), axisLine: { lineStyle: { color: t.border } }, axisLabel: { color: t.labelTertiary, fontSize: t.fontData } }, yAxis: { type: 'value', axisLine: { lineStyle: { color: t.border } }, axisLabel: { color: t.labelTertiary, fontSize: t.fontData }, splitLine: { lineStyle: { color: t.border, opacity: 0.5 } } }, series: (series !== null && series !== void 0 ? series : [{ label: '', data }]).map((s, i) => (Object.assign({ name: s.label, type: 'line', smooth: true, showSymbol: true, symbolSize: 6, data: s.data.map(d => d.value) }, optItemStyleColor(s.color, i, series)))), legend: series !== undefined ? { bottom: 0, textStyle: { color: t.labelTertiary, fontSize: t.fontData } } : undefined });
        }
        case 'radar': {
            // Indicators come from the first series' labels; each series is one
            // polygon. `data` alone is treated as a single unnamed series.
            const entries = series !== null && series !== void 0 ? series : [{ label: '', data }];
            const indicators = ((_d = (_c = entries[0]) === null || _c === void 0 ? void 0 : _c.data) !== null && _d !== void 0 ? _d : []).map(d => ({ name: d.label, max: undefined }));
            const completeEntries = entries.flatMap((entry, index) => {
                const values = entry.data.map(d => typeof d.value === 'number' && Number.isFinite(d.value) ? d.value : null);
                // 雷达图需要完整坐标；缺失数据不能在原点显示为真实零值。
                return values.some(value => value === null) ? [] : [{ entry, index, values: values }];
            });
            const max = Math.max(...completeEntries.flatMap(({ values }) => values), 1);
            return Object.assign(Object.assign({}, base), { tooltip: tt({ trigger: 'item' }), legend: { bottom: 0, textStyle: { color: t.labelTertiary, fontSize: t.fontData } }, radar: {
                    indicator: indicators.map(i => ({ name: i.name, max: Math.ceil(max * 1.1) })),
                    splitLine: { lineStyle: { color: t.border } },
                    splitArea: { show: false },
                    axisLine: { lineStyle: { color: t.border } },
                    axisName: { color: t.labelTertiary, fontSize: t.fontData },
                }, series: [{
                        type: 'radar',
                        symbolSize: 5,
                        areaStyle: { opacity: 0.12 },
                        data: completeEntries.map(({ entry, index, values }) => (Object.assign({ name: entry.label, value: values }, optItemStyleColor(entry.color, index, series)))),
                    }] });
        }
        case 'gauge': {
            // One gauge per datum (usually a single KPI).
            return Object.assign(Object.assign({}, base), { tooltip: tt({ trigger: 'item' }), series: data.slice(0, 4).map((d, i) => ({
                    type: 'gauge',
                    startAngle: 210,
                    endAngle: -30,
                    min: 0,
                    max: Math.max(Number(d.value) || 0, 100),
                    center: data.length > 1 ? [`${(i + 0.5) * (100 / Math.min(data.length, 4))}%`, '58%'] : ['50%', '58%'],
                    radius: data.length > 1 ? '62%' : '82%',
                    progress: { show: true, width: 12 },
                    axisLine: { lineStyle: { width: 12, color: [[1, t.border]] } },
                    axisTick: { show: false },
                    splitLine: { show: false },
                    axisLabel: { show: false },
                    pointer: { show: false },
                    title: { offsetCenter: [0, '32%'], color: t.labelTertiary, fontSize: t.fontData },
                    detail: { valueAnimation: true, fontSize: t.fontDisplay, offsetCenter: [0, '2%'], formatter: '{value}', color: t.labelPrimary },
                    data: [{ value: Number(d.value) || 0, name: d.label }],
                })) });
        }
        case 'funnel': {
            return Object.assign(Object.assign({}, base), { tooltip: tt({ trigger: 'item', formatter: '{b}: {c}' }), legend: { bottom: 0, textStyle: { color: t.labelTertiary, fontSize: t.fontData } }, series: [{
                        type: 'funnel',
                        left: '8%',
                        width: '84%',
                        top: 16,
                        bottom: 40,
                        gap: 2,
                        label: { position: 'inside', color: '#fff', fontSize: t.fontData, formatter: '{b} {c}' },
                        itemStyle: { borderWidth: 0 },
                        data: data.map(d => ({ name: d.label, value: Number(d.value) || 0 })),
                    }] });
        }
        case 'treemap': {
            return Object.assign(Object.assign({}, base), { tooltip: tt({ trigger: 'item', formatter: '{b}: {c}' }), series: [{
                        type: 'treemap',
                        roam: false,
                        nodeClick: false,
                        breadcrumb: { show: false },
                        upperLabel: { show: false },
                        label: { color: t.labelPrimary, fontSize: t.fontData },
                        itemStyle: { borderColor: t.bgLayer1, borderWidth: 2, gapWidth: 2 },
                        data: data.map(d => ({ name: d.label, value: Number(d.value) || 0 })),
                    }] });
        }
        case 'sankey': {
            const links = (_e = node.links) !== null && _e !== void 0 ? _e : [];
            const names = data.length > 0
                ? data.map(d => d.label)
                : [...new Set(links.flatMap(l => [l.from, l.to]))];
            return Object.assign(Object.assign({}, base), { tooltip: tt({ trigger: 'item' }), series: [{
                        type: 'sankey',
                        left: 8,
                        right: 8,
                        top: 12,
                        bottom: 12,
                        nodeGap: 12,
                        lineStyle: { color: 'gradient', curveness: 0.5, opacity: 0.32 },
                        label: { color: t.labelSecondary, fontSize: t.fontData },
                        emphasis: { focus: 'adjacency' },
                        data: names.map(name => ({ name })),
                        links: links.map(l => { var _a; return ({ source: l.from, target: l.to, value: (_a = l.value) !== null && _a !== void 0 ? _a : 1 }); }),
                    }] });
        }
        case 'graph': {
            const links = (_f = node.links) !== null && _f !== void 0 ? _f : [];
            const names = data.length > 0
                ? data.map(d => d.label)
                : [...new Set(links.flatMap(l => [l.from, l.to]))];
            // Node size follows its degree, so hubs read as hubs without extra data.
            const degree = new Map();
            for (const l of links) {
                degree.set(l.from, ((_g = degree.get(l.from)) !== null && _g !== void 0 ? _g : 0) + 1);
                degree.set(l.to, ((_h = degree.get(l.to)) !== null && _h !== void 0 ? _h : 0) + 1);
            }
            return Object.assign(Object.assign({}, base), { tooltip: tt({ trigger: 'item' }), series: [{
                        type: 'graph',
                        layout: 'force',
                        roam: true,
                        label: { show: true, color: t.labelSecondary, fontSize: t.fontMeta },
                        force: { repulsion: 200, edgeLength: 80 },
                        lineStyle: { color: t.border, curveness: 0.1 },
                        emphasis: { focus: 'adjacency' },
                        data: names.map(name => { var _a; return ({ name, symbolSize: 16 + ((_a = degree.get(name)) !== null && _a !== void 0 ? _a : 0) * 5 }); }),
                        links: links.map(l => ({ source: l.from, target: l.to })),
                    }] });
        }
        case 'heatmap': {
            // Rows come from `series` (one row per entry), columns from the first
            // row's labels — the same shape the other presets use.
            const rows = series !== null && series !== void 0 ? series : [{ label: '', data }];
            const cols = ((_k = (_j = rows[0]) === null || _j === void 0 ? void 0 : _j.data) !== null && _k !== void 0 ? _k : []).map(d => d.label);
            const values = rows.flatMap((row, y) => row.data.flatMap((d, x) => typeof d.value === 'number' && Number.isFinite(d.value) ? [[x, y, d.value]] : []));
            const max = Math.max(...values.map(v => v[2]), 1);
            return Object.assign(Object.assign({}, base), { tooltip: tt({ trigger: 'item', position: 'top' }), grid: { left: 64, right: 16, top: 16, bottom: 48 }, xAxis: { type: 'category', data: cols, splitArea: { show: false }, axisLabel: { color: t.labelTertiary, fontSize: t.fontData }, axisLine: { lineStyle: { color: t.border } } }, yAxis: { type: 'category', data: rows.map(r => r.label), splitArea: { show: false }, axisLabel: { color: t.labelTertiary, fontSize: t.fontData }, axisLine: { lineStyle: { color: t.border } } }, visualMap: { min: 0, max, calculable: true, orient: 'horizontal', left: 'center', bottom: 0, textStyle: { color: t.labelTertiary, fontSize: t.fontData } }, series: [{ type: 'heatmap', data: values, label: { show: values.length <= 60, color: t.labelPrimary, fontSize: t.fontData }, itemStyle: { borderColor: t.bgLayer1, borderWidth: 2 } }] });
        }
        case 'bigline': {
            // Long series: symbols off, area wash, inside + slider zoom.
            return Object.assign(Object.assign({}, base), { tooltip: tt({ trigger: 'axis' }), grid: { left: 48, right: 20, top: 24, bottom: 56 }, dataZoom: [
                    { type: 'inside', start: 0, end: 45 },
                    { type: 'slider', height: 16, bottom: 8, borderColor: t.border, textStyle: { color: t.labelTertiary, fontSize: t.fontData } },
                ], xAxis: { type: 'category', boundaryGap: false, data: data.map(d => d.label), axisLabel: { color: t.labelTertiary, fontSize: t.fontData }, axisLine: { lineStyle: { color: t.border } } }, yAxis: { type: 'value', axisLabel: { color: t.labelTertiary, fontSize: t.fontData }, splitLine: { lineStyle: { color: t.border, opacity: 0.5 } } }, series: (series !== null && series !== void 0 ? series : [{ label: '', data }]).map((s2, i) => (Object.assign({ name: s2.label, type: 'line', smooth: true, showSymbol: false, areaStyle: { opacity: 0.12 }, data: s2.data.map(d => d.value) }, optItemStyleColor(s2.color, i, series)))), legend: series !== undefined ? { bottom: 26, textStyle: { color: t.labelTertiary, fontSize: t.fontData } } : undefined });
        }
        default: {
            // 'bar' or unspecified
            return Object.assign(Object.assign({}, base), { tooltip: tt({ trigger: 'axis', axisPointer: { type: 'shadow' } }), xAxis: { type: 'category', data: data.map(d => d.label), axisLine: { lineStyle: { color: t.border } }, axisLabel: { color: t.labelTertiary, fontSize: t.fontData } }, yAxis: { type: 'value', axisLine: { lineStyle: { color: t.border } }, axisLabel: { color: t.labelTertiary, fontSize: t.fontData }, splitLine: { lineStyle: { color: t.border, opacity: 0.5 } } }, series: (series !== null && series !== void 0 ? series : [{ label: '', data }]).map(s => ({
                    name: s.label,
                    type: 'bar',
                    barMaxWidth: 40,
                    itemStyle: Object.assign({ borderRadius: [4, 4, 2, 2] }, (s.color !== undefined ? { color: s.color } : {})),
                    data: s.data.map(d => d.value),
                })), legend: series !== undefined ? { bottom: 0, textStyle: { color: t.labelTertiary, fontSize: t.fontData } } : undefined });
        }
    }
}
/** Per-series itemStyle.color override when the preset series declares one
 * (aligns with the `chart` node which respects `series[].color`). */
function optItemStyleColor(color, _i, _series) {
    return color !== undefined ? { itemStyle: { color } } : {};
}
/** ECharts merges component arrays by index. A style update must leave data,
 * zoom ranges and legend selections in the live instance. */
function presetAppearance(option, colors) {
    const result = {};
    for (const [key, value] of Object.entries(option)) {
        if (key === 'data' || key === 'links')
            continue;
        if (key === 'fontSize' || key === 'sizeRange' ||
            (colors && (key === 'color' || key === 'borderColor' || key === 'backgroundColor'))) {
            result[key] = value;
        }
        else if (Array.isArray(value)) {
            const children = value.map(item => item !== null && typeof item === 'object'
                ? presetAppearance(item, colors) : {});
            // ECharts merges component arrays by index. Keep empty entries so a
            // slider's text style cannot be applied to the preceding inside zoom.
            if (children.some(child => Object.keys(child).length > 0))
                result[key] = children;
        }
        else if (value !== null && typeof value === 'object') {
            const child = presetAppearance(value, colors);
            if (Object.keys(child).length > 0)
                result[key] = child;
        }
    }
    return result;
}
/** Only walk known theme defaults. Explicit chart styles win, including on
 * individual axes and legends in an array. A theme switch sends only defaults. */
function withThemeDefaults(option, defaults, patchOnly) {
    const result = patchOnly ? {} : Object.assign({}, option);
    for (const [key, fallback] of Object.entries(defaults)) {
        const current = option[key];
        if (current === undefined) {
            result[key] = fallback;
            continue;
        }
        const nested = obj(fallback);
        if (!nested)
            continue;
        const record = obj(current);
        if (record)
            result[key] = withThemeDefaults(record, nested, patchOnly);
        else if (Array.isArray(current)) {
            result[key] = current.map(item => {
                const entry = obj(item);
                return entry ? withThemeDefaults(entry, nested, patchOnly) : item;
            });
        }
    }
    return result;
}
function themeAwareOption(node, el, change) {
    if (node.option === undefined) {
        const preset = presetOption(node, el);
        return change ? presetAppearance(preset, change === 'theme') : preset;
    }
    const t = themeColors(el);
    const raw = node.option;
    const axis = {
        axisLabel: { color: t.labelSecondary },
        axisLine: { lineStyle: { color: t.border } },
        splitLine: { lineStyle: { color: t.border } },
    };
    return withThemeDefaults(raw, Object.assign(Object.assign(Object.assign({ textStyle: { color: t.labelPrimary } }, (raw.xAxis !== undefined ? { xAxis: axis } : {})), (raw.yAxis !== undefined ? { yAxis: axis } : {})), (raw.legend !== undefined ? { legend: { textStyle: { color: t.labelSecondary } } } : {})), change !== undefined);
}
