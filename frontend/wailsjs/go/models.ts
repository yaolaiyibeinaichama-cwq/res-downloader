export namespace core {

	export class PlaybackInfo {
	    Token: string;
	    Size: number;

	    static createFrom(source: any = {}) {
	        return new PlaybackInfo(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Token = source["Token"];
	        this.Size = source["Size"];
	    }
	}
	export class ResponseData {
	    code: number;
	    message: string;
	    data: any;

	    static createFrom(source: any = {}) {
	        return new ResponseData(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.data = source["data"];
	    }
	}

}

export namespace shared {

	export class MediaInfo {
	    Id: string;
	    Url: string;
	    UrlSign: string;
	    CoverUrl: string;
	    Size: number;
	    Domain: string;
	    Classify: string;
	    Suffix: string;
	    SavePath: string;
	    Status: string;
	    DecodeKey: string;
	    Description: string;
	    ContentType: string;
	    OtherData: Record<string, string>;

	    static createFrom(source: any = {}) {
	        return new MediaInfo(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Id = source["Id"];
	        this.Url = source["Url"];
	        this.UrlSign = source["UrlSign"];
	        this.CoverUrl = source["CoverUrl"];
	        this.Size = source["Size"];
	        this.Domain = source["Domain"];
	        this.Classify = source["Classify"];
	        this.Suffix = source["Suffix"];
	        this.SavePath = source["SavePath"];
	        this.Status = source["Status"];
	        this.DecodeKey = source["DecodeKey"];
	        this.Description = source["Description"];
	        this.ContentType = source["ContentType"];
	        this.OtherData = source["OtherData"];
	    }
	}

}
