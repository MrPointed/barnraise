// A small force layout for the knowledge graph: nodes repel, links pull,
// everything drifts to the centre. A few hundred nodes at most, so a plain
// O(n²) pass is fast enough; positions are kept by node id between runs so
// the graph does not jump when a live event adds a node.

export type GNode = { id: string; x?: number; y?: number; vx?: number; vy?: number; fixed?: boolean; r: number };
export type GLink = { source: string; target: string; strength?: number; length?: number };

const kept = new Map<string, { x: number; y: number }>();

export function layout(nodes: GNode[], links: GLink[], width: number, height: number, iterations = 260): void {
	const cx = width / 2;
	const cy = height / 2;
	const byId = new Map(nodes.map((n) => [n.id, n]));
	for (const n of nodes) {
		const k = kept.get(n.id);
		if (k) {
			n.x = k.x;
			n.y = k.y;
		} else {
			// New nodes start near a linked node, or on a ring around the centre.
			const link = links.find((l) => (l.source === n.id && kept.has(l.target)) || (l.target === n.id && kept.has(l.source)));
			const anchor = link ? kept.get(link.source === n.id ? link.target : link.source) : undefined;
			const a = Math.random() * Math.PI * 2;
			const d = anchor ? 30 : Math.min(width, height) * 0.35;
			n.x = (anchor?.x ?? cx) + Math.cos(a) * d;
			n.y = (anchor?.y ?? cy) + Math.sin(a) * d;
		}
		n.vx = 0;
		n.vy = 0;
	}
	const fresh = nodes.some((n) => !kept.has(n.id));
	const steps = fresh ? iterations : Math.min(60, iterations);
	for (let it = 0; it < steps; it++) {
		const alpha = 1 - it / steps;
		for (let i = 0; i < nodes.length; i++) {
			const a = nodes[i];
			for (let j = i + 1; j < nodes.length; j++) {
				const b = nodes[j];
				let dx = a.x! - b.x!;
				let dy = a.y! - b.y!;
				let d2 = dx * dx + dy * dy;
				if (d2 < 0.01) {
					dx = Math.random() - 0.5;
					dy = Math.random() - 0.5;
					d2 = 0.25;
				}
				const min = a.r + b.r + 6;
				const f = (900 * alpha) / d2 + (d2 < min * min ? 2 : 0);
				const d = Math.sqrt(d2);
				a.vx! += (dx / d) * f;
				a.vy! += (dy / d) * f;
				b.vx! -= (dx / d) * f;
				b.vy! -= (dy / d) * f;
			}
		}
		for (const l of links) {
			const a = byId.get(l.source);
			const b = byId.get(l.target);
			if (!a || !b) continue;
			const dx = b.x! - a.x!;
			const dy = b.y! - a.y!;
			const d = Math.sqrt(dx * dx + dy * dy) || 1;
			const want = l.length ?? 70;
			const f = ((d - want) / d) * 0.06 * (l.strength ?? 1) * alpha;
			a.vx! += dx * f;
			a.vy! += dy * f;
			b.vx! -= dx * f;
			b.vy! -= dy * f;
		}
		for (const n of nodes) {
			if (n.fixed) continue;
			n.vx! += (cx - n.x!) * 0.004 * alpha;
			n.vy! += (cy - n.y!) * 0.004 * alpha;
			n.vx! *= 0.6;
			n.vy! *= 0.6;
			n.x = Math.max(n.r + 4, Math.min(width - n.r - 4, n.x! + n.vx!));
			n.y = Math.max(n.r + 4, Math.min(height - n.r - 4, n.y! + n.vy!));
		}
	}
	for (const n of nodes) kept.set(n.id, { x: n.x!, y: n.y! });
}
