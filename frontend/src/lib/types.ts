// The shapes the API answers with (only the fields the page reads).
import type { Adv } from "./advanced";

export type JobStatus = "queued" | "running" | "done" | "failed" | "cancelled";
export type MediaKind = "image" | "video" | "audio";

export interface Job {
  id: string;
  status: JobStatus;
  stage?: string;
  error?: string;
  progress?: number;
  live?: number; // when the runner last saved tela's live preview of this render (api/jobs/{id}/preview)
  kind: "image" | "video" | "film";
  recipe: string;
  title?: string;
  url?: string;
  poster_url?: string;
  ref?: string;
  width?: number;
  height?: number;
  duration?: number;
  created: number;
  started?: number;
  finished?: number;
  starred?: boolean;
  parent?: string;
  edit_source?: { url: string; width: number; height: number; kind: string };
  can_refine?: boolean;
  can_upscale?: boolean;
  project?: string;
  shot?: string;
  params?: Record<string, any>;
  tela_request?: Record<string, any>;
  loras?: { file: string; strength: number }[];
  inputs_url?: Record<string, string[]>;
}

/** a file the server knows (an upload, a take, a derived file), as /api/upload and /api/media give it */
export interface Media {
  ref: string;
  url: string;
  kind: MediaKind;
  width?: number;
  height?: number;
  duration?: number;
  cuts?: number[];
}

export interface UploadItem {
  name: string;
  original?: string;
  ref: string;
  url: string;
  kind: MediaKind;
  bytes: number;
  width?: number;
  height?: number;
  duration?: number;
  uploaded: number;
  jobs: number;
  projects: string[];
  active?: boolean;
  tela?: TelaMeta | null;
}

export interface TelaMeta {
  version?: string;
  recipe?: string;
  prompt?: string;
  negative?: string;
  model?: string;
  loras: string[];
  width?: number;
  height?: number;
  seconds?: number;
  seed: number | null;
  steps?: number;
  cfg: number | null;
  options: string[];
  inputs: string[];
}

export type LibKind = "actor" | "scene" | "prop";

export interface EntryItem {
  id: string;
  src: string;
  url: string;
  type: "image" | "audio";
  label: string;
  width?: number;
  height?: number;
}

export interface Entry {
  id: string;
  name: string;
  note: string;
  items: EntryItem[];
  used?: number;
}

export type Library = Record<LibKind, Entry[]>;

export interface Slot {
  key: string;
  type: MediaKind;
  label: string;
  hint: string;
  tag: string;
  min: number;
  max: number;
}

export interface Recipe {
  id: string;
  name: string;
  blurb: string;
  kind: "image" | "video";
  family?: string;
  slots: Slot[];
  idea_hint?: string;
  guide?: { intro: string; skeleton: string; tips: string[] } | null;
  aspects?: string[];
  aspect_lock?: boolean;
  aspect_from?: string;
  fixed_size?: boolean;
  max_side?: number | null;
  mp?: Record<string, number>;
  lift?: boolean;
  finish?: string[];
  sound_options?: string[];
  extend?: boolean;
  whole_video?: boolean;
  guide_video?: boolean;
  control?: boolean;
  remake?: boolean;
}

export interface RecipeSpec {
  recipes: Recipe[];
  aspects: string[];
  image_mp: Record<string, number>;
  video_mp: Record<string, number>;
  video_short?: Record<string, number>;
  sound_label: Record<string, string>;
  control_modes: Record<string, string>;
  dials?: string[];
}

export interface Status {
  queue: number;
  engine: { state: string; busy?: number; gpu?: string };
}

export interface Card {
  id: string;
  type: "image" | "audio";
  src: string;
  url?: string;
  name: string;
  role: string;
  note: string;
}

export interface ShotRef { id: string; items: string[] }

export interface Shot {
  id: string;
  title: string;
  seconds: number;
  text: string;
  dialogue: string;
  cards: string[];
  refs: ShotRef[];
  link: "cut" | "chain" | "extend";
  prompt: string;
  chosen: string | null;
  keys?: ShotKey[];
  /** a sketch of this shot's framing (分镜草稿), each panel a cut inside it; "" = none */
  board?: string;
  adv?: Adv; // 高级设置; nothing = the defaults
}

/** a keyframe of a shot: its first frame, its last frame, or a frame `at` seconds in */
export interface ShotKey { src: string; pos: "first" | "last" | "mid"; at?: number }

export interface Project {
  id: string;
  rev?: number;
  title: string;
  story: string;
  style: string;
  /** the look it is made in (a Skill id), "" = none chosen, "auto" = the AI still has to choose */
  skill: string;
  /** why the AI chose it, "" when the user did */
  skill_why?: string;
  logline?: string;
  /** the sketched storyboard (分镜草稿) AI 拆分镜 follows, "" = none */
  board?: string;
  aspect: string;
  quality: string;
  sound: string;
  cast: Partial<Record<LibKind, string[]>>;
  cards: Card[];
  shots: Shot[];
  music: { card: string | null; volume: number };
}

/** a look a film can be made in: the AI plans and writes by it */
export interface Skill { id: string; name: string; about: string }

export interface ProjectSummary {
  id: string;
  title: string;
  cover?: string;
  seconds: number;
  shots: number;
  updated: number;
}
