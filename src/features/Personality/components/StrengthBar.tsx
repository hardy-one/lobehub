'use client';

import * as stylex from '@stylexjs/stylex';

import { styles } from '../style';

interface StrengthBarProps {
  /** Accessible name, e.g. "Ni strength". */
  label: string;
  /** Percent 0–100. The numeric value is always printed next to the bar as well. */
  percent: number;
}

const StrengthBar = ({ label, percent }: StrengthBarProps) => (
  <div
    aria-label={label}
    aria-valuemax={100}
    aria-valuemin={0}
    aria-valuenow={Math.round(percent)}
    className={stylex.props(styles.bar).className}
    role={'meter'}
  >
    <div
      className={stylex.props(styles.barFill).className}
      style={{ width: `${Math.max(2, Math.min(100, percent))}%` }}
    />
  </div>
);

export default StrengthBar;
