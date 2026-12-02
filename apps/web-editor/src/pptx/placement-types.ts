import { z } from 'zod';

const geometrySchema = z.object({ x: z.number().int(), y: z.number().int(), cx: z.number().int().positive(), cy: z.number().int().positive() });
const textStyleSchema = z.object({ size: z.number().int().min(6).max(72), bold: z.boolean(), italic: z.boolean() });
export type TextStyle = z.infer<typeof textStyleSchema>;
const authoringSchema = z.object({
  kind: z.enum(['textBox', 'rectangle', 'ellipse', 'picture']),
  delete: z.boolean(),
  forward: z.boolean(),
  back: z.boolean(),
  style: textStyleSchema.optional(),
});
const rgb = z.string().regex(/^#[0-9A-F]{6}$/);
const paint = z.union([rgb, z.literal('transparent')]);
const insetSchema = z.number().int().min(0).max(3600000);
const fontFamily = z.string().regex(/^[\p{L}\p{N} -]{1,64}$/u);
const textRunPreviewSchema = z.object({
  run: z.number().int().positive(),
  text: textStyleSchema,
  textColor: rgb,
  fontFamily,
});
const rotationSchema = z.number().int().gt(-21600000).lt(21600000).optional();
const cropSide = z.number().int().min(0).max(95000);
const cropSchema = z.tuple([cropSide, cropSide, cropSide, cropSide])
  .refine(([left, top, right, bottom]) => left + right <= 95000 && top + bottom <= 95000);
const previewSchema = z.discriminatedUnion('kind', [
  z.object({ kind: z.literal('picture'), rotation: rotationSchema, crop: cropSchema.optional() }),
  z.object({
    kind: z.enum(['textBox', 'rectangle', 'ellipse']), rotation: rotationSchema,
    run: z.number().int().positive().optional(), text: textStyleSchema,
    fill: paint, stroke: paint, strokeWidth: z.number().int().min(0).max(360000).default(0),
    textColor: rgb, fontFamily: fontFamily.optional(),
    textRuns: z.array(textRunPreviewSchema).min(2).max(32).optional(),
    insets: z.tuple([insetSchema, insetSchema, insetSchema, insetSchema]),
    horizontal: z.enum(['center', 'end']).optional(),
    vertical: z.enum(['center', 'end']).optional(),
    noWrap: z.boolean().optional(),
  }),
]);
const groupScale = z.number().min(0.125).max(8);
export const objectSchema = z.object({
  id: z.number().int().positive(), name: z.string(), kind: z.enum(['shape', 'picture', 'group']), geometry: geometrySchema,
  aspectLocked: z.boolean(), moveOnly: z.boolean().optional(), groupId: z.number().int().positive().optional(), layer: z.number().int().nonnegative().optional(),
  groupScale: z.tuple([groupScale, groupScale]).optional(), authoring: authoringSchema.optional(), preview: previewSchema.optional(),
});
export type Geometry = z.infer<typeof geometrySchema>;
export type SlideObject = z.infer<typeof objectSchema>;
