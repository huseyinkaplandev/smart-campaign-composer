// Phosphor icons (ph, MIT), fetched with the better-icons CLI and inlined by the build.
import arrowsClockwise from './arrows-clockwise.svg?raw';
import caretRight from './caret-right.svg?raw';
import chatText from './chat-text.svg?raw';
import checkCircleFill from './check-circle-fill.svg?raw';
import circle from './circle.svg?raw';
import circleFill from './circle-fill.svg?raw';
import circleNotch from './circle-notch.svg?raw';
import clockCounterClockwise from './clock-counter-clockwise.svg?raw';
import envelopeSimple from './envelope-simple.svg?raw';
import info from './info.svg?raw';
import list from './list.svg?raw';
import lock from './lock.svg?raw';
import mapPin from './map-pin.svg?raw';
import paperPlaneTilt from './paper-plane-tilt.svg?raw';
import pencilSimple from './pencil-simple.svg?raw';
import plus from './plus.svg?raw';
import sparkle from './sparkle.svg?raw';
import tray from './tray.svg?raw';
import users from './users.svg?raw';
import warning from './warning.svg?raw';
import x from './x.svg?raw';
import xCircleFill from './x-circle-fill.svg?raw';

export const ICONS = {
  'arrows-clockwise': arrowsClockwise,
  'caret-right': caretRight,
  'chat-text': chatText,
  'check-circle-fill': checkCircleFill,
  circle,
  'circle-fill': circleFill,
  'circle-notch': circleNotch,
  'clock-counter-clockwise': clockCounterClockwise,
  'envelope-simple': envelopeSimple,
  info,
  list,
  lock,
  'map-pin': mapPin,
  'paper-plane-tilt': paperPlaneTilt,
  'pencil-simple': pencilSimple,
  plus,
  sparkle,
  tray,
  users,
  warning,
  x,
  'x-circle-fill': xCircleFill,
};

export type IconName = keyof typeof ICONS;
