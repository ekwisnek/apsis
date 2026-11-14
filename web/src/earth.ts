import {Cartesian3,Credit,DirectionalLight,SingleTileImageryProvider} from '@cesium/engine';
import type {CesiumWidget} from '@cesium/engine';

export const MIN_ORBITAL_ALTITUDE=5_000_000;
export const MAX_ORBITAL_ALTITUDE=100_000_000;

export function resetOrbitalView(widget:CesiumWidget,animate=true){
 const view={destination:Cartesian3.fromDegrees(-35,20,23_000_000),orientation:{heading:0,pitch:-Math.PI/2,roll:0}};
 if(animate)widget.camera.flyTo(view);else widget.camera.setView(view);
}

export function configureOrbitalGlobe(widget:CesiumWidget){
 const {scene,camera}=widget;
 const controller=scene.screenSpaceCameraController;
 controller.enableCollisionDetection=true;
 controller.minimumZoomDistance=MIN_ORBITAL_ALTITUDE;
 controller.maximumZoomDistance=MAX_ORBITAL_ALTITUDE;
 resetOrbitalView(widget,false);
 // Viewer-facing illumination keeps the catalog's backdrop readable at every
 // simulation time. It is presentation lighting, not a solar day/night model.
 const light=new DirectionalLight({direction:Cartesian3.clone(camera.directionWC),intensity:1.0});
 scene.light=light;
 scene.globe.enableLighting=true;
 scene.globe.dynamicAtmosphereLighting=false;
 scene.globe.showGroundAtmosphere=false;
 scene.globe.vertexShadowDarkness=0.35;
 scene.preRender.addEventListener(()=>{
  // Cesium's zoom distance is relative to its picked target and can vary while
  // tilted. Enforce actual ellipsoid altitude too, including during inertia.
  const p=camera.positionCartographic;
  if(p.height<MIN_ORBITAL_ALTITUDE-1||p.height>MAX_ORBITAL_ALTITUDE+1){
   const altitude=Math.max(MIN_ORBITAL_ALTITUDE,Math.min(MAX_ORBITAL_ALTITUDE,p.height));
   camera.setView({destination:Cartesian3.fromRadians(p.longitude,p.latitude,altitude),orientation:{heading:camera.heading,pitch:camera.pitch,roll:camera.roll}});
  }
  Cartesian3.clone(camera.directionWC,light.direction);
 });
}

export async function addLocalEarthTexture(widget:CesiumWidget){
 const imagery=await SingleTileImageryProvider.fromUrl('/earth/blue-marble-4k.jpg',{
  credit:new Credit('NASA Blue Marble',true),
 });
 widget.scene.globe.imageryLayers.addImageryProvider(imagery);
}
