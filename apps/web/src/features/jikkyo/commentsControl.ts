/** 実況コメントを流せるか。流せればコメントの出どころ（label）、流せなければ理由（reason） */
type CommentsAvailability =
  | { available: true; label: string }
  | { available: false; reason: string };

/** 操作部（PlayerControls）の実況コメントのボタン。流せないときは disabledReason に理由を入れる */
export const commentsControl = (
  value: boolean,
  onChange: (value: boolean) => void,
  availability: CommentsAvailability,
) => ({
  value,
  onChange,
  label: availability.available ? availability.label : undefined,
  disabledReason: availability.available ? undefined : availability.reason,
});
