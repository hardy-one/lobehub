export type PlantModel = 'maple' | 'sage' | 'fern' | 'moss';

const PLANT_MODELS = new Set<string>(['maple', 'sage', 'fern', 'moss']);

/**
 * Magpie lists its routing groups either with their `group/` prefix or, with
 * bare model IDs enabled, under their bare name. Other `provider/…` prefixes
 * name a single provider's model and keep the default icon.
 */
export const getPlantModel = (model?: string): PlantModel | undefined => {
  if (!model) return undefined;

  const id = model.toLowerCase();
  const name = id.startsWith('group/') ? id.slice('group/'.length) : id;

  return PLANT_MODELS.has(name) ? (name as PlantModel) : undefined;
};
