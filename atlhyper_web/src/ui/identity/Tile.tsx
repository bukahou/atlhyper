/**
 * 图标里的字由样式画（data-mark），不进文字：复制、读屏时名字前面不会多一个字母。
 * 服务是带颜色的方块，里面是短名字的头一个字；数据库、缓存、网址、外面的对方是空框。颜色在 identity.css（一共七种，0 是灰的）。
 */
import { Icon } from "@/ui/primitives/icons";

interface TileProps {
  small?: boolean;
}

export const ServiceTile = ({ of, small }: TileProps & { of: { initial: string; color: number } }) => (
  <i className={`tile hue${of.color}${small ? " sm" : ""}`} data-mark={of.initial} aria-hidden="true" />
);

/** mark：数据库图标里的字；不给 = 网址、外面的对方 */
export const OtherTile = ({ mark, small }: TileProps & { mark?: string }) => (
  <i className={`tile other${small ? " sm" : ""}`} data-mark={mark || undefined} aria-hidden="true">
    {!mark && <Icon name="globe" />}
  </i>
);
