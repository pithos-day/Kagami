/** ニコニコ実況のコメントのコマンド（mail 欄。例: "184 ue red big"） */

export type CommentPosition = 'naka' | 'ue' | 'shita';
export type CommentSize = 'big' | 'medium' | 'small';
export type CommentStyle = { color: string; position: CommentPosition; size: CommentSize };

// ニコニコのコメントの色の名前
const COLORS: Record<string, string> = {
  white: '#ffffff',
  red: '#ff0000',
  pink: '#ff8080',
  orange: '#ffc000',
  yellow: '#ffff00',
  green: '#00ff00',
  cyan: '#00ffff',
  blue: '#0000ff',
  purple: '#c000ff',
  black: '#000000',
  white2: '#cccc99',
  niconicowhite: '#cccc99',
  red2: '#cc0033',
  truered: '#cc0033',
  pink2: '#ff33cc',
  orange2: '#ff6600',
  passionorange: '#ff6600',
  yellow2: '#999900',
  madyellow: '#999900',
  green2: '#00cc66',
  elementalgreen: '#00cc66',
  cyan2: '#00cccc',
  blue2: '#3399ff',
  marineblue: '#3399ff',
  purple2: '#6633cc',
  nobleviolet: '#6633cc',
  black2: '#666666',
};

const POSITIONS = new Set<string>(['naka', 'ue', 'shita']);
const SIZES = new Set<string>(['big', 'medium', 'small']);

/** mail 欄から色・位置・大きさを読む。知らないコマンドは無視する */
export const parseCommand = (mail: string | undefined): CommentStyle => {
  const style: CommentStyle = { color: COLORS.white, position: 'naka', size: 'medium' };
  for (const word of (mail ?? '').toLowerCase().split(/\s+/)) {
    if (/^#[0-9a-f]{6}$/.test(word)) style.color = word;
    else if (word in COLORS) style.color = COLORS[word];
    else if (POSITIONS.has(word)) style.position = word as CommentPosition;
    else if (SIZES.has(word)) style.size = word as CommentSize;
  }
  return style;
};
