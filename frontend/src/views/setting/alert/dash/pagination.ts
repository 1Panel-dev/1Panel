interface AlertPage<Row> {
    items?: Row[];
    total: number;
}

export async function loadAlertPage<Row extends { createdAt?: string }>(
    page: number,
    pageSize: number,
    clusterAlerts: Row[],
    loadAgentPage?: (page: number, pageSize: number) => Promise<AlertPage<Row>>,
): Promise<AlertPage<Row>> {
    const start = (page - 1) * pageSize;
    if (!loadAgentPage) return { items: clusterAlerts.slice(start, start + pageSize), total: clusterAlerts.length };
    if (!clusterAlerts.length) return loadAgentPage(page, pageSize);

    const firstAgentIndex = Math.max(0, start - clusterAlerts.length);
    const windowSize = start + pageSize - firstAgentIndex;
    const firstAgentPage = Math.floor(firstAgentIndex / windowSize) + 1;
    const offset = firstAgentIndex % windowSize;
    const first = await loadAgentPage(firstAgentPage, windowSize);
    const agentAlerts = (first.items ?? []).slice(offset);
    if (agentAlerts.length < windowSize && firstAgentIndex + agentAlerts.length < first.total) {
        const next = await loadAgentPage(firstAgentPage + 1, windowSize);
        agentAlerts.push(...(next.items ?? []).slice(0, windowSize - agentAlerts.length));
    }
    const timestamp = (row: Row) => Date.parse(row.createdAt ?? '') || 0;
    const merged = [...agentAlerts, ...clusterAlerts].sort((left, right) => timestamp(right) - timestamp(left));
    const offsetInMerged = start - firstAgentIndex;
    return {
        items: merged.slice(offsetInMerged, offsetInMerged + pageSize),
        total: first.total + clusterAlerts.length,
    };
}
