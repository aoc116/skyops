// The form keeps a draft string so an empty input never silently becomes 22.
export function parseAssetPort(text: string): number | null {
  if (!/^[0-9]{1,5}$/.test(text)) return null
  const value = Number(text)
  return Number.isInteger(value) && value >= 1 && value <= 65535 ? value : null
}

export function suggestedAssetPort(type: string): string {
  switch (type) {
    case 'panel':
    case 'cdn_master':
    case 'cdn_node':
      return '443'
    case 'rdp_server':
      return '3389'
    default:
      return '22'
  }
}

export function nextAssetPort(text: string, previousType: string, type: string, touched: boolean): string {
  if (touched || text !== suggestedAssetPort(previousType)) return text
  return suggestedAssetPort(type)
}
